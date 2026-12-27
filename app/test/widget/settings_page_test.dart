import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:prism_ui/prism_ui.dart' show Switch, TextField;
import 'package:tailnet/src/core/api.dart';
import 'package:tailnet/src/models/models.dart';

import '../support/fake_tailnet_api.dart';
import '../support/test_app.dart';

Future<TestHarness> _openSettings(
  WidgetTester tester, {
  FakeTailnetApi? api,
  Size size = const Size(1280, 2100),
}) async {
  final harness = await pumpTailnetApp(tester, api: api, size: size);
  await tester.tap(find.byKey(const Key('nav-settings')));
  await tester.pumpAndSettle();
  return harness;
}

void main() {
  testWidgets('interface picker lists interfaces and saves a partial patch', (
    tester,
  ) async {
    final api = FakeTailnetApi();
    await _openSettings(tester, api: api);

    expect(
      tester
          .widget<Text>(find.byKey(const Key('settings-interface-value')))
          .data,
      'WLAN · 192.168.1.20/24',
    );

    await tester.tap(find.byKey(const Key('interface-selector')));
    await tester.pumpAndSettle();
    expect(find.text('选择网卡'), findsOneWidget);
    expect(find.byKey(const Key('interface-option-WLAN')), findsOneWidget);
    expect(find.byKey(const Key('interface-option-Ethernet')), findsOneWidget);
    expect(find.byKey(const Key('interface-option-Loopback')), findsOneWidget);
    expect(find.byKey(const Key('interface-option-none')), findsOneWidget);
    expect(find.text('回环'), findsOneWidget);

    await tester.tap(find.byKey(const Key('interface-option-Ethernet')));
    await tester.pumpAndSettle();
    expect(
      tester
          .widget<Text>(find.byKey(const Key('settings-interface-value')))
          .data,
      'Ethernet · 10.0.0.8/24',
    );

    final statusCallsBefore = api.fetchStatusCalls;
    await tester.tap(find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();

    expect(api.settingsPatches, [
      {'interfaceName': 'Ethernet'},
    ]);
    expect(api.fetchStatusCalls, statusCallsBefore + 1);
    expect(
      find.descendant(
        of: find.byKey(const Key('settings-feedback')),
        matching: find.text('设置已保存'),
      ),
      findsOneWidget,
    );
    expect(
      tester
          .widget<Text>(find.byKey(const Key('settings-interface-value')))
          .data,
      'Ethernet · 10.0.0.8/24',
    );
  });

  testWidgets('invalid listen address is blocked before calling the API', (
    tester,
  ) async {
    final api = FakeTailnetApi();
    await _openSettings(tester, api: api);

    await tester.enterText(
      find.byKey(const Key('listen-addr-field')),
      '0.0.0.0:7891',
    );
    await tester.pump();
    await tester.tap(find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();

    expect(find.text('仅支持回环地址 127.0.0.1、localhost 或 [::1]'), findsOneWidget);
    expect(api.settingsPatches, isEmpty);
    expect(find.text('请先修正表单中的错误'), findsOneWidget);

    await tester.enterText(
      find.byKey(const Key('listen-addr-field')),
      '127.0.0.1:99999',
    );
    await tester.pump();
    await tester.tap(find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();
    expect(find.text('端口需在 1-65535 之间'), findsOneWidget);
    expect(api.settingsPatches, isEmpty);
  });

  testWidgets('invalid control URL is rejected', (tester) async {
    final api = FakeTailnetApi();
    await _openSettings(tester, api: api);

    await tester.enterText(
      find.byKey(const Key('control-url-field')),
      'ftp://example.com',
    );
    await tester.pump();
    await tester.tap(find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();

    expect(find.text('请输入有效的 http:// 或 https:// 地址'), findsOneWidget);
    expect(api.settingsPatches, isEmpty);
  });

  testWidgets('missing interface shows prompt and no-op save is local', (
    tester,
  ) async {
    final api = FakeTailnetApi(
      status: testStatus(
        state: CoreState.unconfigured,
        interfaceName: '',
        proxyListening: false,
      ),
      settings: testSettings(interfaceName: ''),
    );
    await pumpTailnetApp(tester, api: api, size: const Size(1280, 2100));
    // Auto-switch lands on settings because interfaceName is empty.
    expect(find.byKey(const Key('settings-page')), findsOneWidget);
    expect(find.byKey(const Key('settings-interface-warning')), findsOneWidget);
    expect(
      tester
          .widget<Text>(find.byKey(const Key('settings-interface-value')))
          .data,
      '未选择网卡（仅控制 API）',
    );

    await tester.tap(find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();
    expect(api.settingsPatches, isEmpty);
    expect(find.text('没有需要保存的更改'), findsOneWidget);
  });

  testWidgets('toggles, auth key visibility and text fields build the patch', (
    tester,
  ) async {
    final api = FakeTailnetApi();
    await _openSettings(tester, api: api);

    await tester.tap(find.byKey(const Key('allow-public-switch')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('accept-routes-switch')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('exit-node-allow-lan-switch')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('ephemeral-switch')));
    await tester.pump();
    await tester.enterText(
      find.byKey(const Key('exit-node-field')),
      'auto:any',
    );
    await tester.enterText(find.byKey(const Key('hostname-field')), 'my-pc');
    await tester.enterText(
      find.byKey(const Key('auth-key-field')),
      'tskey-auth-secret',
    );
    await tester.pump();

    expect(
      tester.widget<Switch>(find.byKey(const Key('allow-public-switch'))).value,
      isTrue,
    );
    expect(
      tester
          .widget<TextField>(find.byKey(const Key('auth-key-field')))
          .obscureText,
      isTrue,
    );
    await tester.tap(find.byKey(const Key('auth-key-visible')));
    await tester.pump();
    expect(
      tester
          .widget<TextField>(find.byKey(const Key('auth-key-field')))
          .obscureText,
      isFalse,
    );
    expect(
      find.text('关闭时只允许 tailnet/子网/exit-node 路由，公网直连需显式开启'),
      findsOneWidget,
    );

    await tester.tap(find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();
    expect(api.settingsPatches.single, {
      'hostname': 'my-pc',
      'authKey': 'tskey-auth-secret',
      'exitNode': 'auto:any',
      'acceptRoutes': true,
      'allowPublic': true,
      'ephemeral': true,
      'exitNodeAllowLanAccess': false,
    });
  });

  testWidgets('save disables the button while pending and reports failures', (
    tester,
  ) async {
    final api = FakeTailnetApi();
    api.updateSettingsGate = Completer<void>();
    await _openSettings(tester, api: api, size: const Size(1280, 2100));

    await tester.tap(find.byKey(const Key('allow-public-switch')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('settings-save')));
    await tester.pump();

    expect(find.text('保存中…'), findsOneWidget);
    await tester.tap(find.byKey(const Key('settings-save')));
    await tester.pump();
    expect(api.settingsPatches, hasLength(1));

    api.updateSettingsGate!.complete();
    await tester.pumpAndSettle();
    expect(api.settingsPatches, hasLength(1));
    expect(find.text('设置已保存'), findsOneWidget);

    api.updateSettingsError = const ApiException(
      'invalid listenAddr',
      statusCode: 400,
    );
    await tester.tap(find.byKey(const Key('accept-routes-switch')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();
    expect(find.textContaining('保存失败：invalid listenAddr'), findsOneWidget);
  });

  testWidgets('refreshing interfaces reloads the picker options', (
    tester,
  ) async {
    final api = FakeTailnetApi();
    await _openSettings(tester, api: api);
    final callsBefore = api.fetchInterfacesCalls;
    api.interfaces = const [
      InterfaceInfo(
        name: 'Wi-Fi 6',
        index: 22,
        addresses: ['10.1.1.5/24'],
        up: true,
      ),
    ];

    await tester.tap(find.byKey(const Key('interface-refresh')));
    await tester.pumpAndSettle();
    expect(api.fetchInterfacesCalls, callsBefore + 1);
    expect(find.text('网卡列表已刷新'), findsOneWidget);

    await tester.tap(find.byKey(const Key('interface-selector')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('interface-option-Wi-Fi 6')), findsOneWidget);
  });

  testWidgets('exit node picker offers auto:any and online peers', (
    tester,
  ) async {
    final api = FakeTailnetApi(
      status: testStatus(
        peers: const [
          Peer(hostname: 'nas', online: true, addresses: ['100.64.0.2']),
          Peer(hostname: 'phone', online: false),
        ],
      ),
    );
    await _openSettings(tester, api: api);

    await tester.tap(find.byKey(const Key('exit-node-picker')));
    await tester.pumpAndSettle();
    expect(find.text('选择出口节点'), findsOneWidget);
    expect(find.byKey(const Key('exit-option-none')), findsOneWidget);
    expect(find.byKey(const Key('exit-option-auto-any')), findsOneWidget);
    expect(find.byKey(const Key('exit-option-nas')), findsOneWidget);
    expect(find.byKey(const Key('exit-option-phone')), findsNothing);
    expect(find.textContaining('auto:any'), findsWidgets);
    expect(find.text('auto'), findsNothing);

    await tester.tap(find.byKey(const Key('exit-option-auto-any')));
    await tester.pumpAndSettle();
    expect(
      tester
          .widget<TextField>(find.byKey(const Key('exit-node-field')))
          .controller!
          .text,
      'auto:any',
    );
  });
}
