import 'package:flutter_test/flutter_test.dart';
import 'package:tailnet/src/models/formatting.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/models/validation.dart';

void main() {
  group('listen address validation', () {
    test('accepts loopback addresses with explicit valid ports', () {
      expect(validateListenAddr('127.0.0.1:7891'), isNull);
      expect(validateListenAddr('localhost:7891'), isNull);
      expect(validateListenAddr('[::1]:7891'), isNull);
      expect(normalizeListenAddress('localhost:7891'), '127.0.0.1:7891');
      expect(normalizeListenAddress('[::1]:07891'), '[::1]:7891');
    });

    test('rejects malformed, non-loopback and invalid ports', () {
      expect(validateListenAddr(''), '请输入监听地址');
      expect(validateListenAddr('127.0.0.1'), isNotNull);
      expect(
        validateListenAddr('0.0.0.0:7891'),
        '仅支持回环地址 127.0.0.1、localhost 或 [::1]',
      );
      expect(validateListenAddr('127.0.0.1:99999'), '端口需在 1-65535 之间');
      expect(validateListenAddr('127.0.0.1:abc'), '端口需在 1-65535 之间');
    });
  });

  group('exit node validation', () {
    test('accepts hostnames, IPs, empty and auto expressions', () {
      expect(validateExitNode(''), isNull);
      expect(validateExitNode('nas'), isNull);
      expect(validateExitNode('nas.tailnet.ts.net.'), isNull);
      expect(validateExitNode('100.64.0.2'), isNull);
      expect(validateExitNode('fd7a:115c:a1e0::2'), isNull);
      expect(validateExitNode('auto:any'), isNull);
      expect(validateExitNode('auto:region=us'), isNull);
    });

    test('rejects blank auto expression, whitespace and invalid host', () {
      expect(validateExitNode('auto:'), 'auto 表达式不能为空');
      expect(validateExitNode('nas pc'), '出口节点不能包含空白字符');
      expect(validateExitNode('auto:any where'), '出口节点不能包含空白字符');
      expect(validateExitNode('fe80::1%eth0'), isNotNull);
      expect(validateExitNode('bad/host'), isNotNull);
      expect(validateExitNode('http://nas'), isNotNull);
    });
  });

  group('port forward validation', () {
    test('validates listen loopback and duplicates', () {
      expect(
        validateForwardListen('127.0.0.1:5432', listenAddr: '127.0.0.1:7891'),
        isNull,
      );
      expect(
        validateForwardListen('[::1]:5432', listenAddr: '127.0.0.1:7891'),
        isNull,
      );
      expect(
        validateForwardListen('', listenAddr: '127.0.0.1:7891'),
        '请输入转发监听地址',
      );
      expect(
        validateForwardListen('0.0.0.0:5432', listenAddr: '127.0.0.1:7891'),
        '转发监听地址仅支持回环地址 127.0.0.1、localhost 或 [::1]',
      );
      expect(
        validateForwardListen('localhost:7891', listenAddr: '127.0.0.1:7891'),
        '转发监听地址不能与主代理监听地址重复',
      );
      expect(
        validateForwardListen(
          'localhost:5432',
          listenAddr: '127.0.0.1:7891',
          otherListens: const ['127.0.0.1:5432'],
        ),
        '转发监听地址不能重复',
      );
    });

    test('validates target host:port syntax', () {
      expect(validateForwardTarget('db.tailnet:5432'), isNull);
      expect(validateForwardTarget('100.64.0.2:5432'), isNull);
      expect(validateForwardTarget('[fd7a::2]:5432'), isNull);
      expect(validateForwardTarget(''), '请输入转发目标地址');
      expect(validateForwardTarget('db.tailnet'), '目标地址需包含显式端口');
      expect(
        validateForwardTarget('http://db.tailnet:5432'),
        '目标地址只能填写 host:port，不能包含协议',
      );
      expect(validateForwardTarget('db.tailnet:5432/path'), '目标地址不能包含路径或查询参数');
      expect(validateForwardTarget('user@db.tailnet:5432'), '目标地址不能包含用户名或密码');
      expect(validateForwardTarget('db.tailnet:0'), '目标端口需在 1-65535 之间');
      expect(validateForwardTarget('db.tailnet:70000'), '目标端口需在 1-65535 之间');
      expect(validateForwardTarget('bad host:5432'), '目标地址不能包含空白字符');
      expect(validateForwardTarget(':5432'), '目标主机格式无效');
      expect(validateForwardTarget('fd7a::2:5432'), '目标主机格式无效');
    });

    test('validates whole forward list including max count', () {
      const rules = [
        ForwardRule(listen: '127.0.0.1:5432', target: 'db.tailnet:5432'),
        ForwardRule(listen: '[::1]:6379', target: 'redis.tailnet:6379'),
      ];
      expect(validateForwardRules(rules, listenAddr: '127.0.0.1:7891'), isNull);
      expect(
        validateForwardRules(const [
          ForwardRule(listen: '127.0.0.1:5432', target: 'a:1'),
          ForwardRule(listen: 'localhost:5432', target: 'b:2'),
        ], listenAddr: '127.0.0.1:7891'),
        contains('不能重复'),
      );
      expect(validateForwardCount(64), isNull);
      expect(validateForwardCount(65), '最多配置 64 条端口转发');
    });
  });

  group('proxy auth validation', () {
    test('disabled state ignores draft values', () {
      final result = validateProxyAuthForm(
        enabled: false,
        username: '',
        password: '',
        passwordFile: '',
      );
      expect(result.isValid, isTrue);
    });

    test('enabled requires username and exactly one credential source', () {
      expect(
        validateProxyAuthForm(
          enabled: true,
          username: '',
          password: 'secret',
          passwordFile: '',
        ).usernameError,
        '启用代理认证时必须填写用户名',
      );
      expect(
        validateProxyAuthForm(
          enabled: true,
          username: 'alice',
          password: '',
          passwordFile: '',
        ).generalError,
        '密码和密码文件至少填写一个',
      );
      expect(
        validateProxyAuthForm(
          enabled: true,
          username: 'alice',
          password: 'secret',
          passwordFile: 'C:/pw.txt',
        ).generalError,
        '密码和密码文件只能填写一个',
      );
      expect(
        validateProxyAuthForm(
          enabled: true,
          username: 'alice',
          password: 'secret',
          passwordFile: '',
        ).isValid,
        isTrue,
      );
      expect(
        validateProxyAuthForm(
          enabled: true,
          username: 'alice',
          password: '',
          passwordFile: 'C:/pw.txt',
        ).isValid,
        isTrue,
      );
    });

    test('enforces 255-byte limits and rejects control characters in path', () {
      expect(
        validateProxyAuthForm(
          enabled: true,
          username: List.filled(256, 'a').join(),
          password: 'secret',
          passwordFile: '',
        ).usernameError,
        '用户名不能超过 255 字节',
      );
      expect(
        validateProxyAuthForm(
          enabled: true,
          username: 'alice',
          password: List.filled(86, '密').join(),
          passwordFile: '',
        ).passwordError,
        '密码不能超过 255 字节',
      );
      expect(
        validateProxyAuthForm(
          enabled: true,
          username: 'alice',
          password: '',
          passwordFile: 'C:/a\nb',
        ).passwordFileError,
        '密码文件路径不能包含换行或空字符',
      );
    });
  });

  group('formatting helpers', () {
    test('formatBytes produces readable units', () {
      expect(formatBytes(0), '0 B');
      expect(formatBytes(999), '999 B');
      expect(formatBytes(1024), '1.00 KiB');
      expect(formatBytes(2048), '2.00 KiB');
      expect(formatBytes(1048576), '1.00 MiB');
      expect(formatBytes(512 * 1024 * 1024), '512 MiB');
    });

    test('formatLastSeen tolerates empty, invalid and RFC3339 values', () {
      expect(formatLastSeen(''), '');
      expect(formatLastSeen('not-a-time'), 'not-a-time');
      expect(
        formatLastSeen('2026-12-27T10:00:00Z'),
        matches(RegExp(r'^2026-12-27 \d{2}:\d{2}$')),
      );
    });

    test('relayCityLabel maps DERP codes to Chinese and avoids peer relay', () {
      expect(relayCityLabel(relay: 'nyc', relayName: 'New York'), '纽约');
      expect(relayCityLabel(relay: 'sfo', relayName: 'San Francisco'), '旧金山');
      expect(relayCityLabel(relay: 'tyo', relayName: 'Tokyo'), '东京');
      expect(relayCityLabel(relay: 'xyz', relayName: 'Custom'), 'Custom');
      expect(relayCityLabel(relay: 'xyz'), '');
      expect(
        relayCityLabel(
          relay: 'sfo',
          relayName: 'San Francisco',
          peerRelay: '203.0.113.2:40000:vni:1',
        ),
        '',
      );
    });

    test(
      'formatPeerConnection merges mode, latency and Chinese relay city',
      () {
        const relayPeer = Peer(
          hostname: 'relay-peer',
          online: true,
          direct: false,
          relay: 'sfo',
          relayName: 'San Francisco',
        );
        const directPeer = Peer(
          hostname: 'direct-peer',
          online: true,
          direct: true,
        );
        expect(formatPeerConnection(relayPeer), '中继 · 旧金山');
        expect(formatPeerConnection(directPeer), '直连');
        expect(
          formatPeerConnection(
            relayPeer,
            ping: const PingResult(
              latencyMs: 384,
              direct: false,
              relay: 'sfo',
              relayName: 'San Francisco',
            ),
          ),
          '中继 · 384ms 旧金山',
        );
        expect(
          formatPeerConnection(
            relayPeer,
            ping: const PingResult(latencyMs: 12, direct: true),
          ),
          '直连 · 12ms',
        );
        expect(
          formatPeerConnection(
            relayPeer,
            ping: const PingResult(
              latencyMs: 30,
              direct: false,
              peerRelay: '203.0.113.2:40000:vni:1',
            ),
          ),
          '中继 · 30ms',
        );
        expect(
          formatPeerConnection(const Peer(online: true, active: true)),
          '在线 · 活跃',
        );
      },
    );

    test('buildHealthSummary uses health then status fallbacks', () {
      final status = CoreStatus.fromJson({
        'state': 'running',
        'version': '0.1.0',
        'interface': {'available': true},
        'proxy': {
          'listening': true,
          'protocols': ['http', 'socks5'],
        },
        'forwards': [
          {'listen': '127.0.0.1:5432', 'target': 'a:1', 'listening': true},
          {'listen': '127.0.0.1:5433', 'target': 'b:2', 'listening': false},
        ],
      });
      final health = CoreHealth.fromJson({
        'ok': true,
        'version': '0.1.0',
        'state': 'running',
        'online': true,
        'interfaceAvailable': true,
        'proxyListening': true,
        'protocols': ['http', 'socks5'],
        'forwardsListening': 1,
        'forwardsTotal': 2,
        'memory': {'heapAllocBytes': 1048576, 'limitBytes': 536870912},
      });
      final summary = buildHealthSummary(status: status, health: health);
      expect(summary, contains('版本 v0.1.0'));
      expect(summary, contains('状态 已连接'));
      expect(summary, contains('协议 http/socks5'));
      expect(summary, contains('转发 1/2'));
      expect(summary, contains('内存 1.00 MiB / 512 MiB'));
      expect(
        buildHealthSummary(status: status, health: null),
        contains('转发 1/2'),
      );
    });
  });
}
