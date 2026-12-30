import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:tailnet/src/models/models.dart';

class ApiException implements Exception {
  const ApiException(this.message, {this.statusCode});

  final String message;
  final int? statusCode;

  @override
  String toString() => message;
}

abstract class TailnetApi {
  bool get hasAdminSession;

  Future<CoreStatus> fetchStatus();

  Future<CoreHealth> fetchHealth();

  Future<List<InterfaceInfo>> fetchInterfaces();

  Future<SettingsResponse> fetchSettings();

  Future<SecurityStatus> fetchSecurity();

  Future<void> setupAdminPassword(String password);

  Future<void> unlockAdmin(String password);

  Future<void> resetSecurity();

  Future<CoreStatus> updateSettings(Map<String, Object?> patch);

  Future<void> login();

  Future<void> logout();

  Future<CoreStatus> setExitNode(String exitNode);

  Future<PingResult> ping(String address);

  Future<void> shutdown();

  void close();
}

class HttpTailnetApi implements TailnetApi {
  HttpTailnetApi({
    required String controlAddress,
    required this.token,
    HttpClient? httpClient,
    DateTime Function()? now,
    this.requestTimeout = const Duration(seconds: 10),
    this.statusTimeout = const Duration(seconds: 5),
    this.shutdownTimeout = const Duration(seconds: 3),
  }) : _baseUri = _parseControlAddress(controlAddress),
       _client = httpClient ?? HttpClient(),
       _now = now ?? DateTime.now {
    _client.connectionTimeout = requestTimeout;
  }

  final String token;
  final Duration requestTimeout;
  final Duration statusTimeout;
  final Duration shutdownTimeout;
  final Uri _baseUri;
  final HttpClient _client;
  final DateTime Function() _now;
  String? _adminToken;
  DateTime? _adminTokenExpiresAt;

  @override
  bool get hasAdminSession {
    final token = _adminToken;
    final expiresAt = _adminTokenExpiresAt;
    if (token == null || expiresAt == null) {
      return false;
    }
    if (!_now().toUtc().isBefore(expiresAt.toUtc())) {
      _clearAdminSession();
      return false;
    }
    return true;
  }

  static Uri _parseControlAddress(String controlAddress) {
    final trimmed = controlAddress.trim();
    if (trimmed.isEmpty) {
      throw ArgumentError.value(controlAddress, 'controlAddress', '控制地址为空');
    }
    final uri = Uri.tryParse(
      trimmed.contains('://') ? trimmed : 'http://$trimmed',
    );
    if (uri == null || uri.host.isEmpty) {
      throw ArgumentError.value(controlAddress, 'controlAddress', '无效的控制地址');
    }
    return uri;
  }

  Future<({int statusCode, String body})> _send(
    String method,
    String path, {
    Object? body,
    required Duration timeout,
    bool admin = false,
  }) async {
    HttpClientRequest? request;
    try {
      final future = () async {
        final req = await _client.openUrl(method, _baseUri.replace(path: path));
        request = req;
        req.headers.set(HttpHeaders.authorizationHeader, 'Bearer $token');
        req.headers.set(HttpHeaders.acceptHeader, 'application/json');
        if (admin && hasAdminSession) {
          req.headers.set('X-Tailnet-Admin-Token', _adminToken!);
        }
        if (body != null) {
          req.headers.contentType = ContentType.json;
          req.write(jsonEncode(body));
        }
        final response = await req.close();
        final text = await utf8.decoder.bind(response).join();
        return (statusCode: response.statusCode, body: text);
      }();
      return await future.timeout(
        timeout,
        onTimeout: () {
          request?.abort();
          throw const ApiException('请求超时');
        },
      );
    } on ApiException {
      rethrow;
    } on TimeoutException {
      throw const ApiException('请求超时');
    } on SocketException catch (error) {
      throw ApiException('无法连接控制服务：${error.message}');
    } on HttpException catch (error) {
      throw ApiException('控制服务通信失败：${error.message}');
    } on IOException catch (error) {
      throw ApiException('控制服务通信失败：$error');
    }
  }

  Future<Map<String, Object?>> _requestJson(
    String method,
    String path, {
    Object? body,
    Duration? timeout,
    bool admin = false,
  }) async {
    final response = await _send(
      method,
      path,
      body: body,
      timeout: timeout ?? requestTimeout,
      admin: admin,
    );
    final decoded = _decodeObject(response.body);
    if (response.statusCode < 200 || response.statusCode >= 300) {
      if (admin && response.statusCode == 403) {
        _clearAdminSession();
      }
      final serverError = decoded?['error'];
      final message = serverError is String && serverError.trim().isNotEmpty
          ? serverError.trim()
          : 'HTTP ${response.statusCode}';
      throw ApiException(message, statusCode: response.statusCode);
    }
    if (decoded == null) {
      if (response.body.trim().isEmpty) {
        return const {};
      }
      throw const ApiException('响应格式错误');
    }
    return decoded;
  }

  static Map<String, Object?>? _decodeObject(String body) {
    if (body.trim().isEmpty) {
      return null;
    }
    try {
      final decoded = jsonDecode(body);
      if (decoded is Map) {
        return {
          for (final entry in decoded.entries)
            entry.key.toString(): entry.value,
        };
      }
    } on FormatException {
      return null;
    }
    return null;
  }

  CoreStatus _statusOf(Map<String, Object?> json) {
    final status = json['status'];
    if (status is! Map) {
      throw const ApiException('响应格式错误：缺少 status');
    }
    return CoreStatus.fromJson({
      for (final entry in status.entries) entry.key.toString(): entry.value,
    });
  }

  @override
  Future<CoreStatus> fetchStatus() async {
    return CoreStatus.fromJson(
      await _requestJson('GET', '/api/status', timeout: statusTimeout),
    );
  }

  @override
  Future<CoreHealth> fetchHealth() async {
    return CoreHealth.fromJson(
      await _requestJson('GET', '/api/health', timeout: statusTimeout),
    );
  }

  @override
  Future<List<InterfaceInfo>> fetchInterfaces() async {
    final json = await _requestJson('GET', '/api/interfaces');
    final rawInterfaces = json['interfaces'];
    if (rawInterfaces is! List) {
      return const [];
    }
    return [
      for (final item in rawInterfaces)
        if (item is Map)
          InterfaceInfo.fromJson({
            for (final entry in item.entries) entry.key.toString(): entry.value,
          }),
    ];
  }

  @override
  Future<SettingsResponse> fetchSettings() async {
    return SettingsResponse.fromJson(
      await _requestJson('GET', '/api/settings'),
    );
  }

  @override
  Future<SecurityStatus> fetchSecurity() async {
    return SecurityStatus.fromJson(
      await _requestJson('GET', '/api/security', timeout: statusTimeout),
    );
  }

  @override
  Future<void> setupAdminPassword(String password) async {
    _storeAdminSession(
      await _requestJson(
        'POST',
        '/api/admin/setup',
        body: {'password': password},
      ),
    );
  }

  @override
  Future<void> unlockAdmin(String password) async {
    _storeAdminSession(
      await _requestJson(
        'POST',
        '/api/admin/unlock',
        body: {'password': password},
      ),
    );
  }

  @override
  Future<void> resetSecurity() async {
    await _requestJson('POST', '/api/admin/reset', body: {'confirm': 'RESET'});
    _clearAdminSession();
  }

  @override
  Future<CoreStatus> updateSettings(Map<String, Object?> patch) async {
    return _statusOf(
      await _requestJson('PUT', '/api/settings', body: patch, admin: true),
    );
  }

  @override
  Future<void> login() async {
    await _requestJson('POST', '/api/login');
  }

  @override
  Future<void> logout() async {
    await _requestJson('POST', '/api/logout', admin: true);
  }

  @override
  Future<CoreStatus> setExitNode(String exitNode) async {
    return _statusOf(
      await _requestJson(
        'POST',
        '/api/exit-node',
        body: {'exitNode': exitNode},
        admin: true,
      ),
    );
  }

  @override
  Future<PingResult> ping(String address) async {
    return PingResult.fromJson(
      await _requestJson('POST', '/api/ping', body: {'address': address}),
    );
  }

  @override
  Future<void> shutdown() async {
    await _requestJson(
      'POST',
      '/api/shutdown',
      timeout: shutdownTimeout < requestTimeout
          ? shutdownTimeout
          : requestTimeout,
    );
  }

  @override
  void close() {
    _clearAdminSession();
    _client.close(force: true);
  }

  void _storeAdminSession(Map<String, Object?> response) {
    final rawToken = response['token'];
    if (rawToken is! String || rawToken.trim().isEmpty) {
      throw const ApiException('管理员令牌响应无效');
    }
    final rawExpires = response['expiresAt'];
    var expiresAt = rawExpires is String
        ? DateTime.tryParse(rawExpires)?.toUtc()
        : null;
    expiresAt ??= _now().toUtc().add(const Duration(minutes: 5));
    _adminToken = rawToken.trim();
    _adminTokenExpiresAt = expiresAt;
  }

  void _clearAdminSession() {
    _adminToken = null;
    _adminTokenExpiresAt = null;
  }
}
