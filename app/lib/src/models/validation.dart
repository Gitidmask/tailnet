import 'dart:convert';
import 'dart:io';

import 'package:tailnet/src/models/config.dart';

const int maxForwardRules = 64;
const int maxProxyAuthBytes = 255;

bool _hasWhitespaceOrControl(String value) {
  for (final rune in value.runes) {
    if (rune <= 0x20 || rune == 0x7f) {
      return true;
    }
  }
  return false;
}

bool _isValidIp(String value) {
  if (value.isEmpty || value.contains('%')) {
    return false;
  }
  return InternetAddress.tryParse(value) != null;
}

bool _isValidHostname(String value) {
  var host = value;
  if (host.endsWith('.')) {
    host = host.substring(0, host.length - 1);
  }
  if (host.isEmpty || host.length > 253) {
    return false;
  }
  final labels = host.split('.');
  final allowed = RegExp(r'^[A-Za-z0-9_-]+$');
  for (final label in labels) {
    if (label.isEmpty || label.length > 63) {
      return false;
    }
    if (label.startsWith('-') || label.endsWith('-')) {
      return false;
    }
    if (!allowed.hasMatch(label)) {
      return false;
    }
  }
  return true;
}

({String host, String portText})? _splitHostPort(String value) {
  if (value.isEmpty) {
    return null;
  }
  if (value.startsWith('[')) {
    final end = value.indexOf(']');
    if (end <= 1 || end + 2 > value.length || value[end + 1] != ':') {
      return null;
    }
    return (
      host: value.substring(0, end + 1),
      portText: value.substring(end + 2),
    );
  }
  final firstColon = value.indexOf(':');
  if (firstColon <= 0 || firstColon != value.lastIndexOf(':')) {
    return null;
  }
  if (firstColon == value.length - 1) {
    return null;
  }
  return (
    host: value.substring(0, firstColon),
    portText: value.substring(firstColon + 1),
  );
}

({
  String? normalized,
  String? formatError,
  String? hostError,
  String? portError,
})
_parseLoopback(String value, {required String formatMessage}) {
  final text = value.trim();
  final parts = _splitHostPort(text);
  if (parts == null) {
    return (
      normalized: null,
      formatError: formatMessage,
      hostError: null,
      portError: null,
    );
  }
  final host = parts.host.toLowerCase();
  final normalizedHost = switch (host) {
    '127.0.0.1' || 'localhost' => '127.0.0.1',
    '[::1]' => '[::1]',
    _ => null,
  };
  if (normalizedHost == null) {
    return (
      normalized: null,
      formatError: null,
      hostError: '仅支持回环地址 127.0.0.1、localhost 或 [::1]',
      portError: null,
    );
  }
  if (!RegExp(r'^\d+$').hasMatch(parts.portText)) {
    return (
      normalized: null,
      formatError: null,
      hostError: null,
      portError: '端口需在 1-65535 之间',
    );
  }
  final port = int.tryParse(parts.portText) ?? 0;
  if (port < 1 || port > 65535) {
    return (
      normalized: null,
      formatError: null,
      hostError: null,
      portError: '端口需在 1-65535 之间',
    );
  }
  return (
    normalized: '$normalizedHost:$port',
    formatError: null,
    hostError: null,
    portError: null,
  );
}

String normalizeListenAddress(String value) {
  final parsed = _parseLoopback(value, formatMessage: '格式错误');
  return parsed.normalized ?? value.trim().toLowerCase();
}

String? validateListenAddr(String value) {
  if (value.trim().isEmpty) {
    return '请输入监听地址';
  }
  final parsed = _parseLoopback(
    value,
    formatMessage: '格式应为 127.0.0.1:7891 或 [::1]:7891',
  );
  return parsed.formatError ?? parsed.hostError ?? parsed.portError;
}

String? validateControlUrl(String value) {
  final text = value.trim();
  if (text.isEmpty) {
    return null;
  }
  final uri = Uri.tryParse(text);
  if (uri == null ||
      (uri.scheme != 'http' && uri.scheme != 'https') ||
      uri.host.isEmpty) {
    return '请输入有效的 http:// 或 https:// 地址';
  }
  return null;
}

String? validateHostname(String value) {
  final text = value.trim();
  if (text.contains(RegExp(r'\s'))) {
    return '主机名不能包含空白字符';
  }
  return null;
}

String? validateExitNode(String value) {
  final text = value.trim();
  if (text.isEmpty) {
    return null;
  }
  if (_hasWhitespaceOrControl(text)) {
    return '出口节点不能包含空白字符';
  }
  if (text.startsWith('auto:')) {
    final expression = text.substring('auto:'.length);
    if (expression.isEmpty) {
      return 'auto 表达式不能为空';
    }
    if (_hasWhitespaceOrControl(expression)) {
      return 'auto 表达式不能包含空白或控制字符';
    }
    return null;
  }
  if (_isValidIp(text) || _isValidHostname(text)) {
    return null;
  }
  return '请输入有效的设备名、IP 或 auto:<表达式>';
}

String? validateForwardListen(
  String value, {
  required String listenAddr,
  Iterable<String> otherListens = const [],
}) {
  if (value.trim().isEmpty) {
    return '请输入转发监听地址';
  }
  final parsed = _parseLoopback(
    value,
    formatMessage: '格式应为 127.0.0.1:5432 或 [::1]:5432',
  );
  if (parsed.formatError != null) {
    return parsed.formatError;
  }
  if (parsed.hostError != null) {
    return '转发监听地址${parsed.hostError}';
  }
  if (parsed.portError != null) {
    return parsed.portError;
  }
  final normalized = parsed.normalized!;
  final mainNormalized = normalizeListenAddress(listenAddr);
  if (normalized == mainNormalized) {
    return '转发监听地址不能与主代理监听地址重复';
  }
  for (final other in otherListens) {
    if (normalizeListenAddress(other) == normalized) {
      return '转发监听地址不能重复';
    }
  }
  return null;
}

String? validateForwardTarget(String value) {
  final text = value.trim();
  if (text.isEmpty) {
    return '请输入转发目标地址';
  }
  if (_hasWhitespaceOrControl(text)) {
    return '目标地址不能包含空白字符';
  }
  if (text.contains('://')) {
    return '目标地址只能填写 host:port，不能包含协议';
  }
  if (text.contains('/') ||
      text.contains(r'\') ||
      text.contains('?') ||
      text.contains('#')) {
    return '目标地址不能包含路径或查询参数';
  }
  if (text.contains('@')) {
    return '目标地址不能包含用户名或密码';
  }
  final parts = _splitHostPort(text);
  if (parts == null) {
    if (!text.contains(':')) {
      return '目标地址需包含显式端口';
    }
    return '目标主机格式无效';
  }
  if (!RegExp(r'^\d+$').hasMatch(parts.portText)) {
    return '目标端口需在 1-65535 之间';
  }
  final port = int.tryParse(parts.portText) ?? 0;
  if (port < 1 || port > 65535) {
    return '目标端口需在 1-65535 之间';
  }
  final host = parts.host;
  if (host.startsWith('[')) {
    final inner = host.substring(1, host.length - 1);
    if (!_isValidIp(inner)) {
      return '目标主机格式无效';
    }
    return null;
  }
  if (host.contains(':') || (!_isValidIp(host) && !_isValidHostname(host))) {
    return '目标主机格式无效';
  }
  return null;
}

String? validateForwardCount(int count) {
  if (count > maxForwardRules) {
    return '最多配置 $maxForwardRules 条端口转发';
  }
  return null;
}

String? validateForwardRules(
  List<ForwardRule> rules, {
  required String listenAddr,
}) {
  final countError = validateForwardCount(rules.length);
  if (countError != null) {
    return countError;
  }
  final seen = <String>{};
  final mainNormalized = normalizeListenAddress(listenAddr);
  for (var index = 0; index < rules.length; index++) {
    final rule = rules[index];
    final listen = rule.listen.trim();
    final parsedListen = validateForwardListen(listen, listenAddr: listenAddr);
    if (parsedListen != null) {
      return '第 ${index + 1} 条转发：$parsedListen';
    }
    final normalized = normalizeListenAddress(listen);
    if (normalized == mainNormalized) {
      return '第 ${index + 1} 条转发：转发监听地址不能与主代理监听地址重复';
    }
    if (!seen.add(normalized)) {
      return '第 ${index + 1} 条转发：转发监听地址不能重复';
    }
    final target = validateForwardTarget(rule.target);
    if (target != null) {
      return '第 ${index + 1} 条转发：$target';
    }
  }
  return null;
}

class ProxyAuthValidation {
  const ProxyAuthValidation({
    this.usernameError,
    this.passwordError,
    this.passwordFileError,
    this.generalError,
  });

  final String? usernameError;
  final String? passwordError;
  final String? passwordFileError;
  final String? generalError;

  bool get isValid =>
      usernameError == null &&
      passwordError == null &&
      passwordFileError == null &&
      generalError == null;

  String? get firstError =>
      usernameError ?? passwordError ?? passwordFileError ?? generalError;
}

ProxyAuthValidation validateProxyAuthForm({
  required bool enabled,
  required String username,
  required String password,
  required String passwordFile,
  bool passwordSet = false,
}) {
  if (!enabled) {
    return const ProxyAuthValidation();
  }
  final trimmedUsername = username.trim();
  final trimmedFile = passwordFile.trim();
  String? usernameError;
  String? passwordError;
  String? passwordFileError;
  String? generalError;
  if (trimmedUsername.isEmpty) {
    usernameError = '启用代理认证时必须填写用户名';
  } else if (utf8.encode(trimmedUsername).length > maxProxyAuthBytes) {
    usernameError = '用户名不能超过 $maxProxyAuthBytes 字节';
  }
  if (utf8.encode(password).length > maxProxyAuthBytes) {
    passwordError = '密码不能超过 $maxProxyAuthBytes 字节';
  }
  if (trimmedFile.contains('\n') ||
      trimmedFile.contains('\r') ||
      trimmedFile.contains('\x00')) {
    passwordFileError = '密码文件路径不能包含换行或空字符';
  }
  final hasPasswordFile = trimmedFile.isNotEmpty;
  final hasPassword = password.isNotEmpty || (passwordSet && !hasPasswordFile);
  if (hasPassword && hasPasswordFile) {
    generalError = '密码和密码文件只能填写一个';
  } else if (!hasPassword && !hasPasswordFile) {
    generalError = '密码和密码文件至少填写一个';
  }
  return ProxyAuthValidation(
    usernameError: usernameError,
    passwordError: passwordError,
    passwordFileError: passwordFileError,
    generalError: generalError,
  );
}
