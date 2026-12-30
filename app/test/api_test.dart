import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:tailnet/src/core/api.dart';
import 'package:tailnet/src/models/models.dart';

void main() {
  const token = 'test-control-token';

  late HttpServer server;
  late List<
    ({
      String method,
      String path,
      String? authorization,
      String? adminToken,
      String body,
    })
  >
  requests;
  late Future<Object?> Function(HttpRequest request, Map<String, Object?>? body)
  handler;

  setUp(() async {
    requests = [];
    handler = (request, body) async => null;
    server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    unawaited(
      server.forEach((request) async {
        final body = await utf8.decoder.bind(request).join();
        final decoded = body.isEmpty
            ? null
            : jsonDecode(body) as Map<String, Object?>;
        requests.add((
          method: request.method,
          path: request.uri.path,
          authorization: request.headers.value(HttpHeaders.authorizationHeader),
          adminToken: request.headers.value('X-Tailnet-Admin-Token'),
          body: body,
        ));
        final result = await handler(request, decoded);
        if (result is _Response) {
          request.response.statusCode = result.statusCode;
          request.response.headers.contentType = ContentType.json;
          request.response.write(jsonEncode(result.body));
        } else if (result is _RawResponse) {
          request.response.statusCode = result.statusCode;
          request.response.write(result.body);
        } else if (result != null) {
          request.response.headers.contentType = ContentType.json;
          request.response.write(jsonEncode(result));
        }
        await request.response.close();
      }),
    );
  });

  tearDown(() async {
    await server.close(force: true);
  });

  String controlAddress() => '127.0.0.1:${server.port}';

  Map<String, Object?> statusJson({
    String state = 'running',
    String error = '',
    String interfaceName = 'WLAN',
    String exitNode = '',
  }) => {
    'state': state,
    'backendState': 'Running',
    'error': error,
    'authUrl': '',
    'hostname': 'tailnet-pc',
    'addresses': ['100.64.0.1'],
    'magicDnsSuffix': 'tail1234.ts.net',
    'online': state == 'running',
    'health': <String>[],
    'routes': <String>[],
    'peers': <Object?>[],
    'config': {
      'interfaceName': interfaceName,
      'listenAddr': '127.0.0.1:7891',
      'hostname': '',
      'authKey': '',
      'controlUrl': '',
      'stateDir': '',
      'acceptRoutes': false,
      'exitNode': exitNode,
      'exitNodeAllowLanAccess': true,
      'ephemeral': false,
      'allowPublic': false,
    },
    'proxy': {
      'listening': state == 'running',
      'address': '127.0.0.1:7891',
      'error': '',
    },
    'interface': {
      'name': interfaceName,
      'index': 4,
      'available': interfaceName.isNotEmpty,
      'error': '',
    },
    'dataDir': 'C:/data',
    'configPath': 'C:/data/config.json',
    'version': '0.1.0',
  };

  group('HttpTailnetApi', () {
    test('fetchStatus sends bearer token and parses status', () async {
      handler = (request, body) async => statusJson();
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
      );

      final status = await api.fetchStatus();

      expect(status.state.label, '已连接');
      expect(status.addresses, ['100.64.0.1']);
      expect(status.magicDnsSuffix, 'tail1234.ts.net');
      expect(requests.single.method, 'GET');
      expect(requests.single.path, '/api/status');
      expect(requests.single.authorization, 'Bearer $token');
      api.close();
    });

    test('fetchStatus rejects when status times out', () async {
      handler = (request, body) async {
        await Future<void>.delayed(const Duration(milliseconds: 300));
        return statusJson();
      };
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
        statusTimeout: const Duration(milliseconds: 30),
      );

      await expectLater(
        api.fetchStatus(),
        throwsA(
          isA<ApiException>().having(
            (error) => error.message,
            'message',
            contains('超时'),
          ),
        ),
      );
      api.close();
    });

    test('fetchHealth sends bearer token and parses health summary', () async {
      handler = (request, body) async => {
        'ok': true,
        'version': '0.1.0',
        'state': 'running',
        'online': true,
        'interfaceAvailable': true,
        'proxyListening': true,
        'protocols': ['http', 'socks5'],
        'forwardsListening': 1,
        'forwardsTotal': 2,
        'error': '',
        'memory': {
          'allocBytes': 1024,
          'heapAllocBytes': 2048,
          'sysBytes': 4096,
          'numGC': 5,
          'limitBytes': 536870912,
        },
      };
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
      );

      final health = await api.fetchHealth();

      expect(health.ok, isTrue);
      expect(health.version, '0.1.0');
      expect(health.state, CoreState.running);
      expect(health.online, isTrue);
      expect(health.protocols, ['http', 'socks5']);
      expect(health.forwardsListening, 1);
      expect(health.forwardsTotal, 2);
      expect(health.memory.heapAllocBytes, 2048);
      expect(requests.single.method, 'GET');
      expect(requests.single.path, '/api/health');
      expect(requests.single.authorization, 'Bearer $token');
      api.close();
    });

    test('fetchInterfaces parses interfaces list', () async {
      handler = (request, body) async => {
        'interfaces': [
          {
            'name': 'WLAN',
            'index': 12,
            'addresses': ['192.168.1.20/24'],
            'up': true,
            'loopback': false,
            'default': true,
          },
          {'name': 'Loopback', 'index': 1, 'up': true, 'loopback': true},
        ],
      };
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
      );

      final interfaces = await api.fetchInterfaces();

      expect(interfaces, hasLength(2));
      expect(interfaces.first.name, 'WLAN');
      expect(interfaces.first.index, 12);
      expect(interfaces.first.isDefault, isTrue);
      expect(interfaces.first.up, isTrue);
      expect(interfaces.last.loopback, isTrue);
      expect(requests.single.path, '/api/interfaces');
      api.close();
    });

    test('fetchSettings parses config and paths', () async {
      handler = (request, body) async => {
        'config': {'interfaceName': 'WLAN', 'allowPublic': true},
        'dataDir': 'C:/data',
        'configPath': 'C:/data/config.json',
      };
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
      );

      final settings = await api.fetchSettings();

      expect(settings.config.interfaceName, 'WLAN');
      expect(settings.config.allowPublic, isTrue);
      expect(settings.dataDir, 'C:/data');
      expect(settings.configPath, 'C:/data/config.json');
      expect(requests.single.path, '/api/settings');
      api.close();
    });

    test('updateSettings PUTs the partial patch and parses status', () async {
      handler = (request, body) async => {
        'status': statusJson(interfaceName: 'Ethernet'),
      };
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
      );

      final status = await api.updateSettings({
        'interfaceName': 'Ethernet',
        'allowPublic': true,
      });

      expect(status.config.interfaceName, 'Ethernet');
      expect(requests.single.method, 'PUT');
      expect(requests.single.path, '/api/settings');
      expect(jsonDecode(requests.single.body), {
        'interfaceName': 'Ethernet',
        'allowPublic': true,
      });
      api.close();
    });

    test('login and logout POST to their endpoints', () async {
      handler = (request, body) async => {'ok': true};
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
      );

      await api.login();
      await api.logout();

      expect(requests.map((request) => request.method), ['POST', 'POST']);
      expect(requests.map((request) => request.path), [
        '/api/login',
        '/api/logout',
      ]);
      api.close();
    });

    test('setExitNode sends exitNode in body and parses status', () async {
      handler = (request, body) async => {
        'status': statusJson(exitNode: 'auto:any'),
      };
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
      );

      final status = await api.setExitNode('auto:any');

      expect(status.config.exitNode, 'auto:any');
      expect(requests.single.method, 'POST');
      expect(requests.single.path, '/api/exit-node');
      expect(jsonDecode(requests.single.body), {'exitNode': 'auto:any'});
      api.close();
    });

    test('ping sends address and parses latency result', () async {
      handler = (request, body) async => {
        'latencyMs': 12,
        'direct': true,
        'peerRelay': '',
        'relay': '',
        'relayName': '',
      };
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
      );

      final result = await api.ping('100.64.0.2');

      expect(result.latencyMs, 12);
      expect(result.direct, isTrue);
      expect(requests.single.method, 'POST');
      expect(requests.single.path, '/api/ping');
      expect(jsonDecode(requests.single.body), {'address': '100.64.0.2'});
      api.close();
    });

    test('shutdown POSTs to /api/shutdown', () async {
      handler = (request, body) async => {'ok': true};
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
      );

      await api.shutdown();

      expect(requests.single.method, 'POST');
      expect(requests.single.path, '/api/shutdown');
      api.close();
    });
  });

  group('error mapping', () {
    test('uses the error field with status code', () async {
      handler = (request, body) async =>
          const _Response(400, {'error': 'invalid listenAddr'});
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
      );

      await expectLater(
        api.updateSettings({'listenAddr': 'bad'}),
        throwsA(
          isA<ApiException>()
              .having((error) => error.message, 'message', 'invalid listenAddr')
              .having((error) => error.statusCode, 'statusCode', 400),
        ),
      );
      api.close();
    });

    test('maps 401 and 501 with server messages', () async {
      handler = (request, body) async =>
          const _Response(401, {'error': 'unauthorized'});
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
      );
      await expectLater(
        api.fetchSettings(),
        throwsA(
          isA<ApiException>()
              .having((error) => error.message, 'message', 'unauthorized')
              .having((error) => error.statusCode, 'statusCode', 401),
        ),
      );
      api.close();

      handler = (request, body) async =>
          const _Response(502, {'error': 'ping failed'});
      final api2 = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
      );
      await expectLater(
        api2.ping('100.64.0.2'),
        throwsA(
          isA<ApiException>()
              .having((error) => error.message, 'message', 'ping failed')
              .having((error) => error.statusCode, 'statusCode', 502),
        ),
      );
      api2.close();
    });

    test('falls back to HTTP status when error body is not JSON', () async {
      handler = (request, body) async => const _RawResponse(500, 'boom');
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
      );

      await expectLater(
        api.login(),
        throwsA(
          isA<ApiException>()
              .having((error) => error.statusCode, 'statusCode', 500)
              .having(
                (error) => error.message,
                'message',
                contains('HTTP 500'),
              ),
        ),
      );
      api.close();
    });

    test('maps malformed success bodies to a clear error', () async {
      handler = (request, body) async => const _RawResponse(200, 'not-json');
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
      );

      await expectLater(
        api.fetchStatus(),
        throwsA(
          isA<ApiException>().having(
            (error) => error.message,
            'message',
            contains('响应'),
          ),
        ),
      );
      api.close();
    });

    test('maps connection failures to a clear error', () async {
      final probe = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final port = probe.port;
      await probe.close(force: true);
      final api = HttpTailnetApi(
        controlAddress: '127.0.0.1:$port',
        token: token,
      );

      await expectLater(
        api.fetchStatus(),
        throwsA(
          isA<ApiException>().having(
            (error) => error.message,
            'message',
            contains('无法连接'),
          ),
        ),
      );
      api.close();
    });

    test('rejects an invalid control address', () {
      expect(
        () => HttpTailnetApi(controlAddress: '', token: token),
        throwsA(isA<ArgumentError>()),
      );
    });

    test('rejects non-loopback control addresses', () {
      for (final address in [
        '192.168.1.20:12345',
        'http://example.com:12345',
        'https://127.0.0.1:12345',
      ]) {
        expect(
          () => HttpTailnetApi(controlAddress: address, token: token),
          throwsA(isA<ArgumentError>()),
        );
      }
    });

    test('bypasses environment proxy for loopback control API', () async {
      handler = (request, body) async => statusJson();
      final status = await HttpOverrides.runZoned(() async {
        final api = HttpTailnetApi(
          controlAddress: controlAddress(),
          token: token,
        );
        try {
          return await api.fetchStatus();
        } finally {
          api.close();
        }
      }, findProxyFromEnvironment: (uri, environment) => 'PROXY 127.0.0.1:1');
      expect(status.state.label, '已连接');
    });

    test('admin unlock issues a token used by sensitive requests', () async {
      final now = DateTime.utc(2026, 12, 30, 6, 55);
      handler = (request, body) async {
        if (request.uri.path == '/api/admin/unlock') {
          return {
            'token': 'admin-session-token',
            'expiresAt': '2026-12-30T07:00:00Z',
          };
        }
        return {'status': statusJson()};
      };
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
        now: () => now,
      );

      await api.unlockAdmin('correct-password');
      expect(api.hasAdminSession, isTrue);
      await api.updateSettings({'interfaceName': 'WLAN'});

      expect(requests.first.path, '/api/admin/unlock');
      expect(jsonDecode(requests.first.body), {'password': 'correct-password'});
      expect(requests.last.path, '/api/settings');
      expect(requests.last.adminToken, 'admin-session-token');
      api.close();
    });

    test('security endpoints setup, read and reset admin session', () async {
      final now = DateTime.utc(2026, 12, 30, 6, 55);
      handler = (request, body) async {
        if (request.uri.path == '/api/security') {
          return {'passwordConfigured': false};
        }
        if (request.uri.path == '/api/admin/setup') {
          return {'token': 'setup-token', 'expiresAt': '2026-12-30T07:00:00Z'};
        }
        if (request.uri.path == '/api/admin/reset') {
          return {'ok': true};
        }
        return const _Response(404, {'error': 'not found'});
      };
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
        now: () => now,
      );

      final status = await api.fetchSecurity();
      expect(status.passwordConfigured, isFalse);
      await api.setupAdminPassword('new-password-123');
      expect(api.hasAdminSession, isTrue);
      await api.resetSecurity();
      expect(api.hasAdminSession, isFalse);

      expect(requests.map((request) => request.path), [
        '/api/security',
        '/api/admin/setup',
        '/api/admin/reset',
      ]);
      expect(jsonDecode(requests[1].body), {'password': 'new-password-123'});
      expect(jsonDecode(requests[2].body), {'confirm': 'RESET'});
      api.close();
    });

    test('admin session expires locally and clears on forbidden', () async {
      var now = DateTime.utc(2026, 12, 30, 6, 0, 0);
      handler = (request, body) async {
        if (request.uri.path == '/api/admin/unlock') {
          return {
            'token': 'expiring-admin-token',
            'expiresAt': '2026-12-30T06:05:00Z',
          };
        }
        if (request.uri.path == '/api/settings') {
          return const _Response(403, {
            'error': 'administrator password required',
          });
        }
        return {'status': statusJson()};
      };
      final api = HttpTailnetApi(
        controlAddress: controlAddress(),
        token: token,
        now: () => now,
      );

      await api.unlockAdmin('correct-password');
      expect(api.hasAdminSession, isTrue);
      await expectLater(
        api.updateSettings({'allowPublic': true}),
        throwsA(
          isA<ApiException>().having(
            (error) => error.statusCode,
            'statusCode',
            403,
          ),
        ),
      );
      expect(api.hasAdminSession, isFalse);

      await api.unlockAdmin('correct-password');
      now = DateTime.utc(2026, 12, 30, 6, 5, 1);
      expect(api.hasAdminSession, isFalse);
      api.close();
    });
  });
}

class _Response {
  const _Response(this.statusCode, this.body);

  final int statusCode;
  final Object? body;
}

class _RawResponse {
  const _RawResponse(this.statusCode, this.body);

  final int statusCode;
  final String body;
}
