import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:tailnet/src/models/models.dart';

void main() {
  group('Config', () {
    test('parses every contract field', () {
      final config = Config.fromJson({
        'interfaceName': 'WLAN',
        'listenAddr': '127.0.0.1:7891',
        'hostname': 'tailnet-pc',
        'authKey': 'tskey-auth-example',
        'controlUrl': 'https://control.example.com',
        'stateDir': 'D:/tailnet/state',
        'acceptRoutes': true,
        'exitNode': 'auto:any',
        'exitNodeAllowLanAccess': false,
        'ephemeral': true,
        'allowPublic': true,
        'forwards': [
          {'listen': '127.0.0.1:5432', 'target': 'db.tailnet:5432'},
          {'listen': '[::1]:6379', 'target': 'redis.tailnet:6379'},
        ],
        'proxyAuth': {
          'username': 'alice',
          'password': 'secret',
          'passwordFile': '',
        },
      });

      expect(config.interfaceName, 'WLAN');
      expect(config.listenAddr, '127.0.0.1:7891');
      expect(config.hostname, 'tailnet-pc');
      expect(config.authKey, 'tskey-auth-example');
      expect(config.controlUrl, 'https://control.example.com');
      expect(config.stateDir, 'D:/tailnet/state');
      expect(config.acceptRoutes, isTrue);
      expect(config.exitNode, 'auto:any');
      expect(config.exitNodeAllowLanAccess, isFalse);
      expect(config.ephemeral, isTrue);
      expect(config.allowPublic, isTrue);
      expect(config.forwards, const [
        ForwardRule(listen: '127.0.0.1:5432', target: 'db.tailnet:5432'),
        ForwardRule(listen: '[::1]:6379', target: 'redis.tailnet:6379'),
      ]);
      expect(
        config.proxyAuth,
        const ProxyAuthConfig(
          username: 'alice',
          password: 'secret',
          passwordFile: '',
        ),
      );
      final json = config.toJson();
      expect(json['forwards'], [
        {'listen': '127.0.0.1:5432', 'target': 'db.tailnet:5432'},
        {'listen': '[::1]:6379', 'target': 'redis.tailnet:6379'},
      ]);
      expect(json['proxyAuth'], {
        'username': 'alice',
        'password': 'secret',
        'passwordFile': '',
      });
    });

    test('falls back to contract defaults for missing fields', () {
      final config = Config.fromJson(const {});

      expect(config.interfaceName, '');
      expect(config.listenAddr, '127.0.0.1:7891');
      expect(config.hostname, '');
      expect(config.authKey, '');
      expect(config.controlUrl, '');
      expect(config.stateDir, '');
      expect(config.acceptRoutes, isFalse);
      expect(config.exitNode, '');
      expect(config.exitNodeAllowLanAccess, isTrue);
      expect(config.ephemeral, isFalse);
      expect(config.allowPublic, isFalse);
      expect(config.forwards, isEmpty);
      expect(config.proxyAuth, const ProxyAuthConfig());
      expect(config.proxyAuth.enabled, isFalse);
    });

    test('tolerates wrong value types', () {
      final config = Config.fromJson({
        'interfaceName': 12,
        'listenAddr': null,
        'hostname': false,
        'authKey': ['x'],
        'controlUrl': {},
        'stateDir': 42,
        'acceptRoutes': 'yes',
        'exitNode': 7,
        'exitNodeAllowLanAccess': 0,
        'ephemeral': 'true',
        'allowPublic': 1,
        'forwards': 'bad',
        'proxyAuth': ['bad'],
      });

      expect(config.interfaceName, '');
      expect(config.listenAddr, '127.0.0.1:7891');
      expect(config.hostname, '');
      expect(config.authKey, '');
      expect(config.controlUrl, '');
      expect(config.stateDir, '');
      expect(config.acceptRoutes, isFalse);
      expect(config.exitNode, '');
      expect(config.exitNodeAllowLanAccess, isTrue);
      expect(config.ephemeral, isFalse);
      expect(config.allowPublic, isFalse);
      expect(config.forwards, isEmpty);
      expect(config.proxyAuth, const ProxyAuthConfig());
    });

    test('tolerates malformed forward and proxy auth entries', () {
      final config = Config.fromJson({
        'forwards': [
          'bad',
          null,
          {'listen': '127.0.0.1:5432', 'target': 12},
          {'listen': '127.0.0.1:5433'},
        ],
        'proxyAuth': {
          'username': 'alice',
          'password': 99,
          'passwordFile': false,
        },
      });

      expect(config.forwards, hasLength(2));
      expect(config.forwards.first.listen, '127.0.0.1:5432');
      expect(config.forwards.first.target, '');
      expect(config.forwards.last.listen, '127.0.0.1:5433');
      expect(config.proxyAuth.username, 'alice');
      expect(config.proxyAuth.password, '');
      expect(config.proxyAuth.passwordFile, '');
      expect(config.proxyAuth.enabled, isTrue);
    });

    test('copyWith changes only the named field', () {
      const config = Config(interfaceName: 'Ethernet', allowPublic: true);
      final updated = config.copyWith(interfaceName: 'WLAN');

      expect(updated.interfaceName, 'WLAN');
      expect(updated.allowPublic, isTrue);
      expect(updated.listenAddr, Config.defaultListenAddr);
      expect(config.interfaceName, 'Ethernet');
    });
  });

  group('CoreState', () {
    test('maps every wire value to its label', () {
      expect(CoreState.fromWire('unconfigured'), CoreState.unconfigured);
      expect(CoreState.fromWire('starting'), CoreState.starting);
      expect(CoreState.fromWire('needs_login'), CoreState.needsLogin);
      expect(CoreState.fromWire('needs_approval'), CoreState.needsApproval);
      expect(CoreState.fromWire('running'), CoreState.running);
      expect(CoreState.fromWire('stopped'), CoreState.stopped);
      expect(CoreState.fromWire('failed'), CoreState.failed);

      expect(CoreState.unconfigured.label, '未配置');
      expect(CoreState.starting.label, '启动中');
      expect(CoreState.needsLogin.label, '需要登录');
      expect(CoreState.needsApproval.label, '需要审批');
      expect(CoreState.running.label, '已连接');
      expect(CoreState.stopped.label, '已停止');
      expect(CoreState.failed.label, '失败');
    });

    test('unknown or missing wire values map to unknown', () {
      expect(CoreState.fromWire('bogus'), CoreState.unknown);
      expect(CoreState.fromWire(null), CoreState.unknown);
      expect(CoreState.fromWire(12), CoreState.unknown);
    });
  });

  group('CoreStatus', () {
    Map<String, Object?> fullStatusJson() => jsonDecode(
      jsonEncode({
        'state': 'running',
        'backendState': 'Running',
        'error': '',
        'authUrl': 'https://login.tailscale.com/a/abc',
        'hostname': 'tailnet-pc',
        'addresses': ['100.64.0.1', 'fd7a:115c:a1e0::1'],
        'magicDnsSuffix': 'tail1234.ts.net',
        'online': true,
        'health': ['warn one'],
        'routes': ['10.0.0.0/8', '192.168.0.0/16'],
        'peers': [
          {
            'id': 'node-nas',
            'hostname': 'nas',
            'os': 'linux',
            'online': true,
            'active': true,
            'direct': false,
            'peerRelay': 'tok',
            'relay': 'nyc',
            'relayName': 'New York',
            'exitNodeOption': true,
            'exitNode': false,
            'rxBytes': 2048,
            'txBytes': 4096,
            'lastSeen': '2026-12-27T10:00:00Z',
            'addresses': ['100.64.0.2'],
          },
          {
            'id': 'node-phone',
            'hostname': 'phone',
            'os': 'android',
            'online': false,
            'active': false,
            'direct': true,
            'peerRelay': '',
            'relay': '',
            'relayName': '',
            'exitNodeOption': false,
            'exitNode': true,
            'rxBytes': 0,
            'txBytes': 0,
            'lastSeen': '',
            'addresses': [],
          },
        ],
        'config': {
          'interfaceName': 'WLAN',
          'listenAddr': '127.0.0.1:7891',
          'hostname': '',
          'authKey': '',
          'controlUrl': '',
          'stateDir': '',
          'acceptRoutes': false,
          'exitNode': '',
          'exitNodeAllowLanAccess': true,
          'ephemeral': false,
          'allowPublic': false,
          'forwards': [
            {'listen': '127.0.0.1:5432', 'target': 'db.tailnet:5432'},
          ],
          'proxyAuth': {'username': '', 'password': '', 'passwordFile': ''},
        },
        'exitNode': 'nas',
        'forwards': [
          {
            'listen': '127.0.0.1:5432',
            'target': 'db.tailnet:5432',
            'listening': true,
            'error': '',
          },
        ],
        'proxy': {
          'listening': true,
          'address': '127.0.0.1:7891',
          'protocols': ['http', 'socks5'],
          'error': '',
        },
        'interface': {
          'name': 'WLAN',
          'index': 12,
          'available': true,
          'error': '',
          'default': true,
        },
        'dataDir': 'C:/Users/test/AppData/Roaming/tailnet',
        'configPath': 'C:/Users/test/AppData/Roaming/tailnet/config.json',
        'version': '0.1.0',
      }),
    ) as Map<String, Object?>;

    test('parses a full status payload', () {
      final status = CoreStatus.fromJson(fullStatusJson());

      expect(status.state, CoreState.running);
      expect(status.backendState, 'Running');
      expect(status.authUrl, 'https://login.tailscale.com/a/abc');
      expect(status.hostname, 'tailnet-pc');
      expect(status.addresses, ['100.64.0.1', 'fd7a:115c:a1e0::1']);
      expect(status.magicDnsSuffix, 'tail1234.ts.net');
      expect(status.online, isTrue);
      expect(status.health, ['warn one']);
      expect(status.routes, ['10.0.0.0/8', '192.168.0.0/16']);
      expect(status.peers, hasLength(2));
      expect(status.peers.first.hostname, 'nas');
      expect(status.peers.first.id, 'node-nas');
      expect(status.peers.first.relayName, 'New York');
      expect(status.peers.first.relay, 'nyc');
      expect(status.peers.first.exitNodeOption, isTrue);
      expect(status.peers.first.exitNode, isFalse);
      expect(status.peers.first.rxBytes, 2048);
      expect(status.peers.first.txBytes, 4096);
      expect(status.peers.first.lastSeen, '2026-12-27T10:00:00Z');
      expect(status.peers.first.addresses, ['100.64.0.2']);
      expect(status.peers.last.exitNode, isTrue);
      expect(status.config.interfaceName, 'WLAN');
      expect(status.config.forwards, hasLength(1));
      expect(status.exitNode, 'nas');
      expect(status.effectiveExitNode, 'nas');
      expect(status.forwards, hasLength(1));
      expect(status.forwards.single.listening, isTrue);
      expect(status.proxy.listening, isTrue);
      expect(status.proxy.address, '127.0.0.1:7891');
      expect(status.proxy.protocols, ['http', 'socks5']);
      expect(status.interface.name, 'WLAN');
      expect(status.interface.index, 12);
      expect(status.interface.available, isTrue);
      expect(status.dataDir, 'C:/Users/test/AppData/Roaming/tailnet');
      expect(status.configPath, endsWith('config.json'));
      expect(status.version, '0.1.0');
      expect(status.isRunning, isTrue);
      expect(status.onlinePeers.map((peer) => peer.hostname), ['nas']);
      expect(status.offlinePeers.map((peer) => peer.hostname), ['phone']);
    });

    test('fills defaults for an empty payload', () {
      final status = CoreStatus.fromJson(const {});

      expect(status.state, CoreState.unknown);
      expect(status.backendState, '');
      expect(status.error, '');
      expect(status.authUrl, '');
      expect(status.hostname, '');
      expect(status.addresses, isEmpty);
      expect(status.magicDnsSuffix, '');
      expect(status.online, isFalse);
      expect(status.health, isEmpty);
      expect(status.routes, isEmpty);
      expect(status.peers, isEmpty);
      expect(status.exitNode, '');
      expect(status.effectiveExitNode, '');
      expect(status.forwards, isEmpty);
      expect(status.config.interfaceName, '');
      expect(status.proxy.listening, isFalse);
      expect(status.proxy.address, '');
      expect(status.proxy.protocols, ['http', 'socks5']);
      expect(status.interface.name, '');
      expect(status.interface.index, 0);
      expect(status.interface.available, isFalse);
      expect(status.dataDir, '');
      expect(status.configPath, '');
      expect(status.version, '');
    });

    test('tolerates wrong nested value types', () {
      final status = CoreStatus.fromJson({
        'state': 99,
        'backendState': false,
        'addresses': '100.64.0.1',
        'health': [1, 'ok', null],
        'routes': {'a': 'b'},
        'peers': [
          'bad',
          null,
          {
            'hostname': 'good',
            'online': 'true',
            'addresses': [1, '100.64.0.3'],
          },
        ],
        'config': 'bad',
        'exitNode': 19,
        'forwards': 'bad',
        'proxy': {'listening': 'yes', 'protocols': 'bad'},
        'interface': {
          'name': 'eth0',
          'index': '12',
          'available': 1,
          'default': 'yes',
        },
        'online': 'true',
      });

      expect(status.state, CoreState.unknown);
      expect(status.backendState, '');
      expect(status.addresses, isEmpty);
      expect(status.health, ['ok']);
      expect(status.routes, isEmpty);
      expect(status.peers, hasLength(1));
      expect(status.peers.single.hostname, 'good');
      expect(status.peers.single.online, isFalse);
      expect(status.peers.single.addresses, ['100.64.0.3']);
      expect(status.peers.single.exitNodeOption, isFalse);
      expect(status.peers.single.rxBytes, 0);
      expect(status.exitNode, '');
      expect(status.forwards, isEmpty);
      expect(status.config.interfaceName, '');
      expect(status.proxy.listening, isFalse);
      expect(status.proxy.protocols, ['http', 'socks5']);
      expect(status.interface.name, 'eth0');
      expect(status.interface.index, 0);
      expect(status.interface.available, isFalse);
      expect(status.online, isFalse);
      expect(status.hasInterface, isFalse);
    });

    test('hasInterface and hasError reflect contract fields', () {
      final running = CoreStatus.fromJson(fullStatusJson());
      expect(running.hasInterface, isTrue);
      expect(running.hasError, isFalse);

      final failed = running.copyWith(
        state: CoreState.failed,
        error: 'bind failed',
      );
      expect(failed.hasError, isTrue);
      expect(failed.isRunning, isFalse);
    });
  });

  group('Peer', () {
    test('prefers relayName over relay and handles missing fields', () {
      final named = Peer.fromJson({
        'hostname': 'nas',
        'relayName': 'Tokyo',
        'relay': 'tok',
        'direct': false,
      });
      expect(named.relayLabel, 'Tokyo');
      expect(named.hasRelay, isTrue);

      final codeOnly = Peer.fromJson({'relay': 'fra'});
      expect(codeOnly.relayLabel, 'fra');
      expect(codeOnly.hasRelay, isTrue);

      final direct = Peer.fromJson({'direct': true});
      expect(direct.relayLabel, '');
      expect(direct.hasRelay, isFalse);
      expect(direct.hostname, '');
      expect(direct.os, '');
      expect(direct.addresses, isEmpty);
    });

    test('parses observability fields and tolerates bad types', () {
      final peer = Peer.fromJson({
        'id': 'node-1',
        'exitNodeOption': true,
        'exitNode': true,
        'rxBytes': 1536,
        'txBytes': 1048576,
        'lastSeen': '2026-12-27T10:00:00Z',
      });
      expect(peer.id, 'node-1');
      expect(peer.exitNodeOption, isTrue);
      expect(peer.exitNode, isTrue);
      expect(peer.rxBytes, 1536);
      expect(peer.txBytes, 1048576);
      expect(peer.hasTraffic, isTrue);
      expect(peer.lastSeen, '2026-12-27T10:00:00Z');

      final bad = Peer.fromJson({
        'id': 1,
        'exitNodeOption': 'yes',
        'rxBytes': 'many',
        'txBytes': null,
        'lastSeen': false,
      });
      expect(bad.id, '');
      expect(bad.exitNodeOption, isFalse);
      expect(bad.rxBytes, 0);
      expect(bad.txBytes, 0);
      expect(bad.lastSeen, '');
      expect(bad.hasTraffic, isFalse);
    });
  });

  group('CoreHealth', () {
    test('parses health summary and memory', () {
      final health = CoreHealth.fromJson({
        'ok': true,
        'version': '0.1.0',
        'state': 'running',
        'online': true,
        'interfaceAvailable': true,
        'proxyListening': true,
        'protocols': ['http', 'socks5'],
        'forwardsListening': 2,
        'forwardsTotal': 3,
        'error': '',
        'memory': {
          'allocBytes': 100,
          'heapAllocBytes': 200,
          'sysBytes': 300,
          'numGC': 4,
          'limitBytes': 536870912,
        },
      });

      expect(health.ok, isTrue);
      expect(health.version, '0.1.0');
      expect(health.state, CoreState.running);
      expect(health.protocols, ['http', 'socks5']);
      expect(health.forwardsListening, 2);
      expect(health.forwardsTotal, 3);
      expect(health.memory.heapAllocBytes, 200);
      expect(health.memory.limitBytes, 536870912);
      expect(health.hasError, isFalse);
    });

    test('tolerates invalid payload and falls back safely', () {
      final health = CoreHealth.fromJson({
        'ok': 'yes',
        'state': 'bogus',
        'protocols': 'http',
        'memory': 'bad',
        'forwardsListening': '2',
      });
      expect(health.ok, isFalse);
      expect(health.state, CoreState.unknown);
      expect(health.protocols, ['http', 'socks5']);
      expect(health.forwardsListening, 0);
      expect(health.memory.heapAllocBytes, 0);
      expect(health.hasError, isTrue);
    });
  });

  group('PingResult', () {
    test('parses latency and relay fields', () {
      final result = PingResult.fromJson({
        'latencyMs': 12,
        'direct': true,
        'peerRelay': 'tok',
        'relay': 'nyc',
        'relayName': 'New York',
      });

      expect(result.latencyMs, 12);
      expect(result.direct, isTrue);
      expect(result.peerRelay, 'tok');
      expect(result.relay, 'nyc');
      expect(result.relayName, 'New York');
      expect(result.relayLabel, 'New York');
    });

    test('rounds numeric latency and tolerates bad values', () {
      expect(PingResult.fromJson({'latencyMs': 11.6}).latencyMs, 12);
      expect(PingResult.fromJson({'latencyMs': '12'}).latencyMs, 0);
      expect(PingResult.fromJson({}).latencyMs, 0);
      expect(PingResult.fromJson({}).direct, isFalse);
      expect(PingResult.fromJson({'latencyMs': -5}).latencyMs, 0);
    });
  });

  group('InterfaceInfo', () {
    test('parses interface fields and tolerates bad values', () {
      final info = InterfaceInfo.fromJson({
        'name': 'WLAN',
        'index': 12.0,
        'addresses': ['192.168.1.20/24', 7],
        'up': true,
        'loopback': false,
      });

      expect(info.name, 'WLAN');
      expect(info.index, 12);
      expect(info.addresses, ['192.168.1.20/24']);
      expect(info.up, isTrue);
      expect(info.loopback, isFalse);
      expect(info.isDefault, isFalse);

      final bad = InterfaceInfo.fromJson({
        'name': 1,
        'index': 'x',
        'addresses': 'nope',
        'up': 1,
        'default': 'yes',
      });
      expect(bad.name, '');
      expect(bad.index, 0);
      expect(bad.addresses, isEmpty);
      expect(bad.up, isFalse);
      expect(bad.loopback, isFalse);
      expect(bad.isDefault, isFalse);
    });

    test('parses default interface flag', () {
      final info = InterfaceInfo.fromJson({'name': 'WLAN', 'default': true});
      expect(info.isDefault, isTrue);
    });
  });

  group('SettingsResponse', () {
    test('parses config and paths', () {
      final response = SettingsResponse.fromJson({
        'config': {'interfaceName': 'Ethernet', 'allowPublic': true},
        'dataDir': 'C:/data',
        'configPath': 'C:/data/config.json',
      });

      expect(response.config.interfaceName, 'Ethernet');
      expect(response.config.allowPublic, isTrue);
      expect(response.config.listenAddr, Config.defaultListenAddr);
      expect(response.dataDir, 'C:/data');
      expect(response.configPath, 'C:/data/config.json');
    });

    test('tolerates missing or invalid values', () {
      final response = SettingsResponse.fromJson({'config': 'oops'});
      expect(response.config.interfaceName, '');
      expect(response.dataDir, '');
      expect(response.configPath, '');
    });
  });
}
