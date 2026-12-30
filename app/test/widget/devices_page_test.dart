import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:tailnet/src/core/api.dart';
import 'package:tailnet/src/models/models.dart';

import '../support/fake_tailnet_api.dart';
import '../support/test_app.dart';

const _peers = [
  Peer(
    id: 'node-nas',
    hostname: 'nas',
    os: 'linux',
    online: true,
    active: true,
    direct: false,
    relay: 'nyc',
    relayName: 'New York',
    exitNodeOption: true,
    addresses: ['100.64.0.2'],
  ),
  Peer(
    id: 'node-laptop',
    hostname: 'laptop',
    os: 'windows',
    online: true,
    active: true,
    direct: true,
    exitNodeOption: true,
    addresses: ['100.64.0.3', 'fd7a:115c:a1e0::3'],
  ),
  Peer(
    hostname: 'phone',
    os: 'android',
    online: false,
    addresses: ['100.64.0.4'],
  ),
];

FakeTailnetApi _devicesApi({String exitNode = ''}) {
  return FakeTailnetApi(
    status: testStatus(peers: _peers, exitNode: exitNode),
  );
}

Future<TestHarness> _openDevices(
  WidgetTester tester, {
  FakeTailnetApi? api,
  Size size = const Size(1240, 1300),
}) async {
  final harness = await pumpTailnetApp(
    tester,
    api: api ?? _devicesApi(),
    size: size,
  );
  await tester.tap(find.byKey(const Key('nav-devices')));
  await tester.pumpAndSettle();
  return harness;
}

void main() {
  testWidgets('groups online and offline peers with relay and OS details', (
    tester,
  ) async {
    await _openDevices(tester);

    expect(find.byKey(const Key('devices-page')), findsOneWidget);
    expect(find.text('在线设备'), findsOneWidget);
    expect(find.text('离线设备'), findsOneWidget);
    expect(find.text('nas'), findsOneWidget);
    expect(find.text('laptop'), findsOneWidget);
    expect(find.text('phone'), findsOneWidget);
    expect(find.text('Linux'), findsOneWidget);
    expect(find.text('Windows'), findsOneWidget);
    expect(find.text('Android'), findsOneWidget);

    expect(
      tester
          .widget<Text>(find.byKey(const Key('peer-connection-100.64.0.2')))
          .data,
      '中继 · 纽约',
    );
    expect(find.text('中继 · New York'), findsNothing);
    expect(find.text('中继 · nyc'), findsNothing);
    expect(
      tester
          .widget<Text>(find.byKey(const Key('peer-connection-100.64.0.3')))
          .data,
      '直连',
    );
    expect(
      tester
          .widget<Text>(find.byKey(const Key('peer-offline-100.64.0.4')))
          .data,
      '离线',
    );
    expect(find.byKey(const Key('peer-connection-100.64.0.4')), findsNothing);
    expect(find.byKey(const Key('peer-ping-100.64.0.4')), findsNothing);
    expect(find.byKey(const Key('peer-ping-100.64.0.2')), findsOneWidget);
    expect(find.byKey(const Key('peer-exit-phone')), findsNothing);
    expect(find.text('100.64.0.3'), findsOneWidget);
    expect(find.text('fd7a:115c:a1e0::3'), findsOneWidget);
    expect(find.text('未设置'), findsOneWidget);
  });

  testWidgets(
    'peer rows put hostname and OS together and addresses in one row',
    (tester) async {
      await _openDevices(tester);

      final hostname = tester.getCenter(find.text('laptop'));
      final os = tester.getCenter(find.text('Windows'));
      expect((hostname.dy - os.dy).abs(), lessThan(1));

      final connection = tester.getTopLeft(
        find.byKey(const Key('peer-connection-100.64.0.3')),
      );
      final address = tester.getTopLeft(
        find.byKey(const Key('peer-address-100.64.0.3')),
      );
      final ipv6 = tester.getTopLeft(
        find.byKey(const Key('peer-address-fd7a:115c:a1e0::3')),
      );
      expect(hostname.dy, lessThan(connection.dy));
      expect(connection.dy, lessThan(address.dy));
      expect((address.dy - ipv6.dy).abs(), lessThan(1));
    },
  );

  testWidgets('peer relay hides the DERP city', (tester) async {
    final api = FakeTailnetApi(
      status: testStatus(
        peers: const [
          Peer(
            hostname: 'relay-peer',
            os: 'linux',
            online: true,
            peerRelay: '203.0.113.2:40000:vni:1',
            relay: 'sfo',
            relayName: 'San Francisco',
            addresses: ['100.64.0.9'],
          ),
        ],
      ),
    );
    await _openDevices(tester, api: api);

    expect(
      tester
          .widget<Text>(find.byKey(const Key('peer-connection-100.64.0.9')))
          .data,
      '中继',
    );
  });

  testWidgets('copying a peer address uses the clipboard', (tester) async {
    final harness = await _openDevices(tester);

    await tester.tap(find.byKey(const Key('peer-copy-100.64.0.3')));
    await tester.pump();
    expect(harness.copied, contains('100.64.0.3'));
  });

  testWidgets('ping shows pending then success with direct latency', (
    tester,
  ) async {
    final api = _devicesApi();
    api.pingGate = Completer<void>();
    api.pingResult = const PingResult(latencyMs: 12, direct: true);
    await _openDevices(tester, api: api);

    await tester.tap(find.byKey(const Key('peer-ping-100.64.0.2')));
    await tester.pump();
    expect(
      find.byKey(const Key('peer-ping-pending-100.64.0.2')),
      findsOneWidget,
    );
    expect(find.text('测速中…'), findsOneWidget);

    api.pingGate!.complete();
    await tester.pumpAndSettle();

    expect(api.pingCalls, ['100.64.0.2']);
    expect(
      tester
          .widget<Text>(find.byKey(const Key('peer-connection-100.64.0.2')))
          .data,
      '直连 · 12ms',
    );
    expect(find.byKey(const Key('peer-ping-result-100.64.0.2')), findsNothing);
    expect(find.byKey(const Key('peer-ping-pending-100.64.0.2')), findsNothing);
  });

  testWidgets('relay ping uses Chinese city and failures are shown', (
    tester,
  ) async {
    final api = _devicesApi();
    api.pingResult = const PingResult(
      latencyMs: 33,
      direct: false,
      relay: 'tyo',
      relayName: 'Tokyo',
    );
    await _openDevices(tester, api: api);

    await tester.tap(find.byKey(const Key('peer-ping-100.64.0.2')));
    await tester.pumpAndSettle();
    expect(
      tester
          .widget<Text>(find.byKey(const Key('peer-connection-100.64.0.2')))
          .data,
      '中继 · 33ms 东京',
    );

    for (final gate in [api.pingGate]) {
      gate?.complete();
    }
    api.pingError = const ApiException('ping failed');
    await tester.tap(find.byKey(const Key('peer-ping-100.64.0.3')));
    await tester.pumpAndSettle();
    final failure = tester.widget<Text>(
      find.byKey(const Key('peer-ping-error-100.64.0.3')),
    );
    expect(failure.data, contains('测速失败'));
    expect(failure.data, contains('ping failed'));
  });

  testWidgets('setting and clearing the exit node updates API and highlight', (
    tester,
  ) async {
    final api = _devicesApi();
    await _openDevices(tester, api: api);

    expect(
      tester.widget<Text>(find.byKey(const Key('exit-node-current'))).data,
      '未设置',
    );
    await tester.tap(find.byKey(const Key('peer-exit-nas')));
    await tester.pumpAndSettle();

    expect(api.exitNodeCalls, ['nas']);
    expect(
      tester.widget<Text>(find.byKey(const Key('exit-node-current'))).data,
      'nas',
    );
    expect(find.text('当前出口节点'), findsWidgets);
    expect(
      find.descendant(
        of: find.byKey(const Key('peer-exit-nas')),
        matching: find.text('取消出口'),
      ),
      findsOneWidget,
    );

    await tester.tap(find.byKey(const Key('exit-node-clear')));
    await tester.pumpAndSettle();
    expect(api.exitNodeCalls, ['nas', '']);
    expect(
      tester.widget<Text>(find.byKey(const Key('exit-node-current'))).data,
      '未设置',
    );
  });

  testWidgets('changing the exit node prompts for administrator unlock', (
    tester,
  ) async {
    final api = FakeTailnetApi(status: testStatus(peers: _peers))
      ..adminSession = false
      ..passwordConfigured = true
      ..adminPassword = 'secret-pass';
    await _openDevices(tester, api: api);

    await tester.tap(find.byKey(const Key('peer-exit-nas')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('admin-password-dialog')), findsOneWidget);
    expect(api.exitNodeCalls, isEmpty);

    await tester.enterText(
      find.byKey(const Key('admin-password-field')),
      'secret-pass',
    );
    await tester.tap(find.byKey(const Key('admin-password-submit')));
    await tester.pumpAndSettle();
    expect(api.exitNodeCalls, ['nas']);
  });

  testWidgets('existing exit node highlights the matching online peer', (
    tester,
  ) async {
    final api = _devicesApi(exitNode: 'nas');
    await _openDevices(tester, api: api);

    expect(
      tester.widget<Text>(find.byKey(const Key('exit-node-current'))).data,
      'nas',
    );
    expect(find.byKey(const Key('exit-node-clear')), findsOneWidget);
    expect(
      find.descendant(
        of: find.byKey(const Key('peer-exit-nas')),
        matching: find.text('取消出口'),
      ),
      findsOneWidget,
    );
  });

  testWidgets('exit node dropdown only lists exitNodeOption peers', (
    tester,
  ) async {
    final peers = [
      Peer.fromJson({
        'id': 'node-nas',
        'hostname': 'nas',
        'online': true,
        'addresses': ['100.64.0.2'],
        'exitNodeOption': true,
      }),
      Peer.fromJson({
        'id': 'node-laptop',
        'hostname': 'laptop',
        'online': true,
        'addresses': ['100.64.0.3'],
        'exitNodeOption': false,
      }),
      Peer.fromJson({
        'id': 'node-phone',
        'hostname': 'phone',
        'online': false,
        'addresses': ['100.64.0.4'],
        'exitNodeOption': true,
      }),
    ];
    final api = FakeTailnetApi(
      status: testStatus(peers: peers, exitNode: 'nas'),
    );
    await _openDevices(tester, api: api);

    await tester.tap(find.byKey(const Key('exit-node-dropdown')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('exit-option-none')), findsOneWidget);
    expect(find.byKey(const Key('exit-option-nas')), findsOneWidget);
    expect(find.byKey(const Key('exit-option-phone')), findsOneWidget);
    expect(find.byKey(const Key('exit-option-laptop')), findsNothing);
    expect(find.byKey(const Key('exit-option-selected-nas')), findsOneWidget);

    await tester.tap(find.byKey(const Key('exit-option-phone')));
    await tester.pumpAndSettle();
    expect(api.exitNodeCalls, ['phone']);
    expect(api.fetchStatusCalls, 2);
  });

  testWidgets('manual exit node fallback validates and applies', (
    tester,
  ) async {
    final api = _devicesApi();
    await _openDevices(tester, api: api);

    await tester.enterText(
      find.byKey(const Key('exit-node-manual-field')),
      'auto:',
    );
    await tester.tap(find.byKey(const Key('exit-node-manual-apply')));
    await tester.pump();
    expect(find.byKey(const Key('exit-node-manual-error')), findsOneWidget);
    expect(api.exitNodeCalls, isEmpty);

    await tester.enterText(
      find.byKey(const Key('exit-node-manual-field')),
      'auto:any',
    );
    await tester.tap(find.byKey(const Key('exit-node-manual-apply')));
    await tester.pumpAndSettle();
    expect(api.exitNodeCalls, ['auto:any']);
  });

  testWidgets('ping all shows per-peer results and tolerates failures', (
    tester,
  ) async {
    final api = _devicesApi();
    api.pingError = const ApiException('network down');
    await _openDevices(tester, api: api);

    expect(find.byKey(const Key('devices-ping-all')), findsOneWidget);
    await tester.tap(find.byKey(const Key('devices-ping-all')));
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('peer-ping-error-100.64.0.2')), findsOneWidget);
    expect(find.byKey(const Key('peer-ping-error-100.64.0.3')), findsOneWidget);
  });

  testWidgets('peer traffic and last seen metadata are rendered', (
    tester,
  ) async {
    final api = FakeTailnetApi(
      status: testStatus(
        peers: [
          Peer.fromJson({
            'hostname': 'nas',
            'online': true,
            'addresses': ['100.64.0.2'],
            'rxBytes': 2048,
            'txBytes': 1048576,
            'lastSeen': '2026-12-27T10:00:00Z',
          }),
        ],
      ),
    );
    await _openDevices(tester, api: api);

    expect(find.byKey(const Key('peer-traffic-nas')), findsOneWidget);
    expect(find.byKey(const Key('peer-last-seen-nas')), findsOneWidget);
    expect(find.textContaining('KiB'), findsWidgets);
    expect(find.textContaining('MiB'), findsWidgets);
  });

  testWidgets(
    'ping all bounds concurrency, keeps mixed results and completes',
    (tester) async {
      final peers = [
        for (var index = 0; index < 5; index++)
          Peer(
            id: 'node-$index',
            hostname: 'peer-$index',
            online: true,
            addresses: ['100.64.0.${index + 10}'],
          ),
      ];
      final api = FakeTailnetApi(status: testStatus(peers: peers))
        ..pingDelay = const Duration(milliseconds: 25)
        ..pingResults['100.64.0.10'] = const PingResult(
          latencyMs: 7,
          direct: true,
        )
        ..pingErrors['100.64.0.11'] = const ApiException('timeout');
      await _openDevices(tester, api: api, size: const Size(1240, 1800));

      await tester.tap(find.byKey(const Key('devices-ping-all')));
      await tester.pump();
      expect(find.byKey(const Key('devices-cancel-ping-all')), findsOneWidget);

      await tester.pumpAndSettle(const Duration(milliseconds: 50));
      expect(api.pingCalls, hasLength(5));
      expect(api.maxConcurrentPingCalls, lessThanOrEqualTo(3));
      expect(api.maxConcurrentPingCalls, greaterThan(1));
      expect(
        tester
            .widget<Text>(find.byKey(const Key('peer-connection-100.64.0.10')))
            .data,
        '直连 · 7ms',
      );
      expect(
        find.byKey(const Key('peer-ping-error-100.64.0.11')),
        findsOneWidget,
      );
      expect(
        find.byKey(const Key('peer-connection-100.64.0.14')),
        findsOneWidget,
      );
      expect(
        tester
            .widget<Text>(find.byKey(const Key('devices-ping-all-summary')))
            .data,
        '全部测速完成：5/5',
      );
    },
  );

  testWidgets('cancelling ping all clears pending and does not start queued', (
    tester,
  ) async {
    final peers = [
      for (var index = 0; index < 5; index++)
        Peer(
          id: 'node-$index',
          hostname: 'peer-$index',
          online: true,
          addresses: ['100.64.0.${index + 20}'],
        ),
    ];
    final api = FakeTailnetApi(status: testStatus(peers: peers))
      ..pingGate = Completer<void>();
    await _openDevices(tester, api: api, size: const Size(1240, 1800));

    await tester.tap(find.byKey(const Key('devices-ping-all')));
    await tester.pump();
    expect(api.pingCalls, hasLength(3));
    expect(
      find.byKey(const Key('peer-ping-pending-100.64.0.20')),
      findsOneWidget,
    );

    await tester.tap(find.byKey(const Key('devices-cancel-ping-all')));
    await tester.pump();
    expect(find.byKey(const Key('devices-ping-all')), findsOneWidget);
    expect(
      tester
          .widget<Text>(find.byKey(const Key('devices-ping-all-summary')))
          .data,
      '已取消测速',
    );
    for (var index = 0; index < 5; index++) {
      expect(
        find.byKey(Key('peer-ping-pending-100.64.0.${index + 20}')),
        findsNothing,
      );
    }

    api.pingGate!.complete();
    await tester.pumpAndSettle();
    expect(api.pingCalls, hasLength(3));
    expect(
      find.byKey(const Key('peer-ping-pending-100.64.0.20')),
      findsNothing,
    );
    expect(
      tester
          .widget<Text>(find.byKey(const Key('peer-connection-100.64.0.20')))
          .data,
      '在线',
    );
  });

  testWidgets(
    'online peers auto-ping every 25 seconds with merged Chinese city',
    (tester) async {
      final api = _devicesApi()
        ..pingResults['100.64.0.2'] = const PingResult(
          latencyMs: 384,
          direct: false,
          relay: 'sfo',
          relayName: 'San Francisco',
        )
        ..pingResults['100.64.0.3'] = const PingResult(
          latencyMs: 12,
          direct: true,
        );
      await _openDevices(tester, api: api);

      expect(api.pingCalls, isEmpty);
      await tester.pump(const Duration(seconds: 25));
      await tester.pump();

      expect(api.pingCalls.toSet(), {'100.64.0.2', '100.64.0.3'});
      expect(
        tester
            .widget<Text>(find.byKey(const Key('peer-connection-100.64.0.2')))
            .data,
        '中继 · 384ms 旧金山',
      );
      expect(
        tester
            .widget<Text>(find.byKey(const Key('peer-connection-100.64.0.3')))
            .data,
        '直连 · 12ms',
      );

      await tester.pump(const Duration(seconds: 25));
      await tester.pump();
      expect(api.pingCalls, hasLength(4));
      expect(
        api.pingCalls.where((address) => address == '100.64.0.4'),
        isEmpty,
      );
    },
  );

  testWidgets('auto ping skips peers with a pending ping', (tester) async {
    final gate = Completer<void>();
    final api = _devicesApi()..pingGates['100.64.0.2'] = gate;
    await _openDevices(tester, api: api);

    await tester.tap(find.byKey(const Key('peer-ping-100.64.0.2')));
    await tester.pump();
    expect(api.pingCalls, ['100.64.0.2']);

    await tester.pump(const Duration(seconds: 25));
    await tester.pump();
    expect(api.pingCalls, contains('100.64.0.3'));
    expect(
      api.pingCalls.where((address) => address == '100.64.0.2'),
      hasLength(1),
    );

    gate.complete();
    await tester.pumpAndSettle();
  });

  testWidgets('ping all blocks the automatic ping tick', (tester) async {
    final gate = Completer<void>();
    final api = _devicesApi()..pingGate = gate;
    await _openDevices(tester, api: api);

    await tester.tap(find.byKey(const Key('devices-ping-all')));
    await tester.pump();
    expect(api.pingCalls, hasLength(2));

    await tester.pump(const Duration(seconds: 25));
    await tester.pump();
    expect(api.pingCalls, hasLength(2));

    gate.complete();
    await tester.pumpAndSettle();
  });

  testWidgets('auto ping stops after leaving the devices page', (tester) async {
    final api = _devicesApi();
    await _openDevices(tester, api: api);

    await tester.tap(find.byKey(const Key('nav-status')));
    await tester.pumpAndSettle();
    await tester.pump(const Duration(seconds: 25));
    await tester.pump();
    expect(api.pingCalls, isEmpty);
  });

  testWidgets('auto ping is skipped while the tailnet is offline', (
    tester,
  ) async {
    final api = FakeTailnetApi(
      status: testStatus(online: false, peers: _peers),
    );
    await _openDevices(tester, api: api);

    await tester.pump(const Duration(seconds: 25));
    await tester.pump();
    expect(api.pingCalls, isEmpty);
  });

  testWidgets('auto ping bounds concurrency across online peers', (
    tester,
  ) async {
    final peers = [
      for (var index = 0; index < 6; index++)
        Peer(
          id: 'node-$index',
          hostname: 'peer-$index',
          online: true,
          addresses: ['100.64.0.${index + 30}'],
        ),
    ];
    final gates = [for (var index = 0; index < 6; index++) Completer<void>()];
    final api = FakeTailnetApi(status: testStatus(peers: peers))
      ..pingResult = const PingResult(latencyMs: 9, direct: true);
    for (var index = 0; index < gates.length; index++) {
      api.pingGates['100.64.0.${index + 30}'] = gates[index];
    }
    await _openDevices(tester, api: api, size: const Size(1240, 2200));

    await tester.pump(const Duration(seconds: 25));
    await tester.pump();
    expect(api.pingCalls, hasLength(3));
    expect(api.maxConcurrentPingCalls, 3);

    for (var index = 0; index < 3; index++) {
      gates[index].complete();
    }
    await tester.pump();
    expect(api.pingCalls, hasLength(6));
    expect(api.maxConcurrentPingCalls, 3);

    for (var index = 3; index < gates.length; index++) {
      gates[index].complete();
    }
    await tester.pumpAndSettle();
  });

  testWidgets('auto ping times out and retries on the next tick', (
    tester,
  ) async {
    final gate = Completer<void>();
    final api = _devicesApi()..pingGate = gate;
    await _openDevices(tester, api: api);

    await tester.pump(const Duration(seconds: 25));
    await tester.pump();
    expect(api.pingCalls, hasLength(2));

    await tester.pump(const Duration(seconds: 3));
    await tester.pump();
    await tester.pump(const Duration(seconds: 22));
    await tester.pump();
    expect(api.pingCalls, hasLength(4));

    gate.complete();
    await tester.pumpAndSettle();
  });

  testWidgets('exit picker fits and scrolls at the minimum window size', (
    tester,
  ) async {
    final peers = [
      for (var index = 0; index < 14; index++)
        Peer(
          id: 'node-$index',
          hostname: 'peer-$index',
          online: true,
          exitNodeOption: true,
          addresses: ['100.64.0.${index + 40}'],
        ),
    ];
    final api = FakeTailnetApi(status: testStatus(peers: peers));
    await _openDevices(tester, api: api, size: const Size(920, 640));

    await tester.tap(find.byKey(const Key('exit-node-dropdown')));
    await tester.pumpAndSettle();
    final dialog = find.byKey(const Key('option-picker-dialog'));
    final rect = tester.getRect(dialog);
    expect(rect.width, closeTo(448, 0.5));
    expect(rect.height, lessThanOrEqualTo(500));
    expect(rect.left, greaterThanOrEqualTo(24));
    expect(rect.top, greaterThanOrEqualTo(24));
    expect(rect.right, lessThanOrEqualTo(920 - 24));
    expect(rect.bottom, lessThanOrEqualTo(640 - 24));
    expect(tester.takeException(), isNull);

    final lastOption = find.byKey(const Key('exit-option-peer-13'));
    await tester.ensureVisible(lastOption);
    await tester.pumpAndSettle();
    expect(lastOption, findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('peer.exitNode highlight works without selector match', (
    tester,
  ) async {
    final api = FakeTailnetApi(
      status: testStatus(
        peers: [
          Peer.fromJson({
            'hostname': 'nas',
            'online': true,
            'exitNode': true,
            'exitNodeOption': true,
            'addresses': ['100.64.0.2'],
          }),
        ],
      ),
    );
    await _openDevices(tester, api: api);

    expect(find.text('当前出口节点'), findsWidgets);
    expect(
      find.descendant(
        of: find.byKey(const Key('peer-exit-nas')),
        matching: find.text('取消出口'),
      ),
      findsOneWidget,
    );
  });
}
