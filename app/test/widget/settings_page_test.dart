import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:prism_ui/prism_ui.dart' show Switch, TextField;
import 'package:tailnet/src/core/api.dart';
import 'package:tailnet/src/desktop/startup_registry.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/ui/widgets/option_picker.dart';

import '../support/fake_tailnet_api.dart';
import '../support/test_app.dart';

Future<TestHarness> _openSettings(
  WidgetTester tester, {
  FakeTailnetApi? api,
  Size size = const Size(1280, 3600),
}) async {
  final harness = await pumpTailnetApp(tester, api: api, size: size);
  await tester.tap(find.byKey(const Key('nav-settings')));
  await tester.pumpAndSettle();
  return harness;
}

Future<void> _tapVisible(WidgetTester tester, Finder finder) async {
  await tester.ensureVisible(finder);
  await tester.pumpAndSettle();
  await tester.tap(finder);
  await tester.pump();
}

void main() {
  testWidgets('option picker stays compact and centered on desktop', (
    tester,
  ) async {
    await _openSettings(tester, size: const Size(1240, 900));

    await tester.tap(find.byKey(const Key('interface-selector')));
    await tester.pumpAndSettle();

    final dialog = find.byKey(const Key('option-picker-dialog'));
    expect(dialog, findsOneWidget);
    final rect = tester.getRect(dialog);
    final screen = tester.view.physicalSize / tester.view.devicePixelRatio;
    expect(rect.width, closeTo(448, 0.5));
    expect(rect.height, lessThanOrEqualTo(500));
    expect(rect.center.dx, closeTo(screen.width / 2, 0.5));
    expect(rect.center.dy, closeTo(screen.height / 2, 0.5));
  });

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

  testWidgets('interface picker uses single-select radio allowlist', (
    tester,
  ) async {
    final api = FakeTailnetApi();
    await _openSettings(tester, api: api);

    await tester.tap(find.byKey(const Key('interface-selector')));
    await tester.pumpAndSettle();

    expect(find.byKey(const Key('interface-radio-WLAN')), findsOneWidget);
    expect(find.byKey(const Key('interface-radio-Ethernet')), findsOneWidget);
    expect(find.byKey(const Key('interface-radio-Loopback')), findsOneWidget);
    expect(find.byKey(const Key('interface-radio-none')), findsOneWidget);
    expect(find.textContaining('黑名单'), findsWidgets);
    expect(find.textContaining('fail-closed'), findsWidgets);
    expect(
      tester
          .widget<OptionRadio>(find.byKey(const Key('interface-radio-WLAN')))
          .selected,
      isTrue,
    );
    expect(
      tester
          .widget<OptionRadio>(
            find.byKey(const Key('interface-radio-Ethernet')),
          )
          .selected,
      isFalse,
    );
    expect(
      tester
          .widget<OptionRadio>(
            find.byKey(const Key('interface-radio-Loopback')),
          )
          .enabled,
      isFalse,
    );

    await tester.tap(find.byKey(const Key('interface-radio-Ethernet')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('option-picker-dialog')), findsNothing);
    expect(
      tester
          .widget<Text>(find.byKey(const Key('settings-interface-value')))
          .data,
      'Ethernet · 10.0.0.8/24',
    );
    expect(find.textContaining('已选择允许网卡 Ethernet'), findsOneWidget);

    await tester.tap(find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();
    expect(api.settingsPatches.single, {'interfaceName': 'Ethernet'});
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
    await pumpTailnetApp(tester, api: api, size: const Size(1280, 3600));
    // Auto-switch lands on settings because interfaceName is empty.
    expect(find.byKey(const Key('settings-page')), findsOneWidget);
    expect(find.byKey(const Key('settings-interface-warning')), findsOneWidget);
    expect(
      tester
          .widget<Text>(find.byKey(const Key('settings-interface-value')))
          .data,
      '未选择允许网卡（全部黑名单，仅控制 API）',
    );

    await tester.tap(find.byKey(const Key('interface-selector')));
    await tester.pumpAndSettle();
    expect(
      tester
          .widget<OptionRadio>(find.byKey(const Key('interface-radio-none')))
          .selected,
      isTrue,
    );
    expect(
      tester
          .widget<OptionRadio>(find.byKey(const Key('interface-radio-WLAN')))
          .selected,
      isFalse,
    );
    await tester.tap(find.byKey(const Key('interface-option-none')));
    await tester.pumpAndSettle();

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
    await _openSettings(tester, api: api, size: const Size(1280, 3600));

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

  testWidgets('save success and failure feedback stays visible near save', (
    tester,
  ) async {
    final api = FakeTailnetApi();
    await _openSettings(tester, api: api, size: const Size(1280, 640));

    await _tapVisible(tester, find.byKey(const Key('allow-public-switch')));
    await _tapVisible(tester, find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();

    final viewHeight =
        tester.view.physicalSize.height / tester.view.devicePixelRatio;
    final feedback = find.byKey(const Key('settings-feedback'));
    final saveButton = find.byKey(const Key('settings-save'));
    expect(
      find.descendant(of: feedback, matching: find.text('设置已保存')),
      findsOneWidget,
    );
    var feedbackRect = tester.getRect(feedback);
    expect(feedbackRect.top, greaterThanOrEqualTo(0));
    expect(feedbackRect.bottom, lessThanOrEqualTo(viewHeight));
    expect(
      feedbackRect.bottom,
      lessThanOrEqualTo(tester.getRect(saveButton).top),
    );

    api.updateSettingsError = const ApiException(
      'invalid listenAddr',
      statusCode: 400,
    );
    await _tapVisible(tester, find.byKey(const Key('accept-routes-switch')));
    await _tapVisible(tester, saveButton);
    await tester.pumpAndSettle();

    expect(
      find.descendant(
        of: feedback,
        matching: find.textContaining('保存失败：invalid listenAddr'),
      ),
      findsOneWidget,
    );
    feedbackRect = tester.getRect(feedback);
    expect(feedbackRect.top, greaterThanOrEqualTo(0));
    expect(feedbackRect.bottom, lessThanOrEqualTo(viewHeight));
    expect(
      feedbackRect.bottom,
      lessThanOrEqualTo(tester.getRect(saveButton).top),
    );
  });

  testWidgets('wrong administrator password shows a Chinese error', (
    tester,
  ) async {
    final api = FakeTailnetApi()
      ..adminSession = false
      ..passwordConfigured = true
      ..adminPassword = 'secret-pass';
    await _openSettings(tester, api: api);

    await _tapVisible(tester, find.byKey(const Key('allow-public-switch')));
    await _tapVisible(tester, find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('admin-password-dialog')), findsOneWidget);

    await tester.enterText(
      find.byKey(const Key('admin-password-field')),
      'wrong-pass',
    );
    await tester.tap(find.byKey(const Key('admin-password-submit')));
    await tester.pumpAndSettle();

    expect(find.text('管理员密码不正确，请重试'), findsOneWidget);
    expect(find.byKey(const Key('admin-password-dialog')), findsOneWidget);
    expect(api.settingsPatches, isEmpty);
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

  testWidgets('exit node picker only offers exitNodeOption peers', (
    tester,
  ) async {
    final api = FakeTailnetApi(
      status: testStatus(
        peers: const [
          Peer(
            hostname: 'nas',
            online: true,
            exitNodeOption: true,
            addresses: ['100.64.0.2'],
          ),
          Peer(
            hostname: 'phone',
            online: false,
            exitNodeOption: true,
            addresses: ['100.64.0.4'],
          ),
          Peer(hostname: 'laptop', online: true),
        ],
      ),
    );
    await _openSettings(tester, api: api);

    await tester.tap(find.byKey(const Key('exit-node-picker')));
    await tester.pumpAndSettle();
    expect(find.text('选择出口节点'), findsOneWidget);
    expect(find.byKey(const Key('exit-option-none')), findsOneWidget);
    expect(find.byKey(const Key('exit-option-nas')), findsOneWidget);
    expect(find.byKey(const Key('exit-option-phone')), findsOneWidget);
    expect(find.byKey(const Key('exit-option-laptop')), findsNothing);
    expect(find.byKey(const Key('exit-option-auto-any')), findsNothing);
    expect(find.textContaining('auto:any'), findsWidgets);
    expect(find.text('auto'), findsNothing);

    await tester.tap(find.byKey(const Key('exit-option-nas')));
    await tester.pumpAndSettle();
    expect(
      tester
          .widget<TextField>(find.byKey(const Key('exit-node-field')))
          .controller!
          .text,
      'nas',
    );
  });

  testWidgets(
    'settings expose forwards, proxy auth, default interface and desktop controls',
    (tester) async {
      final api = FakeTailnetApi();
      await _openSettings(tester, api: api);

      expect(find.byKey(const Key('interface-use-default')), findsOneWidget);
      expect(find.byKey(const Key('forward-add')), findsOneWidget);
      expect(find.byKey(const Key('forward-list-scroll')), findsOneWidget);
      expect(find.byKey(const Key('proxy-auth-switch')), findsOneWidget);
      expect(find.byKey(const Key('proxy-auth-hint')), findsOneWidget);
      expect(find.byKey(const Key('launch-at-login-switch')), findsOneWidget);
      expect(find.byKey(const Key('start-minimized-switch')), findsOneWidget);
      expect(find.byKey(const Key('settings-open-logs')), findsOneWidget);
      expect(find.byKey(const Key('settings-open-config')), findsOneWidget);
    },
  );

  testWidgets('forwards validate duplicates, save and show listener status', (
    tester,
  ) async {
    final api = FakeTailnetApi();
    await _openSettings(tester, api: api);

    await _tapVisible(tester, find.byKey(const Key('forward-add')));
    await tester.enterText(
      find.byKey(const Key('forward-listen-0')),
      '0.0.0.0:5432',
    );
    await tester.enterText(
      find.byKey(const Key('forward-target-0')),
      'db.tailnet',
    );
    await _tapVisible(tester, find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();

    expect(
      find.text('转发监听地址仅支持回环地址 127.0.0.1、localhost 或 [::1]'),
      findsOneWidget,
    );
    expect(find.text('目标地址需包含显式端口'), findsOneWidget);
    expect(find.text('请先修正表单中的错误'), findsOneWidget);
    expect(api.settingsPatches, isEmpty);

    await tester.enterText(
      find.byKey(const Key('forward-listen-0')),
      'localhost:7891',
    );
    await tester.enterText(
      find.byKey(const Key('forward-target-0')),
      'db.tailnet:5432',
    );
    await _tapVisible(tester, find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();
    expect(find.text('转发监听地址不能与主代理监听地址重复'), findsOneWidget);
    expect(api.settingsPatches, isEmpty);

    await tester.enterText(
      find.byKey(const Key('forward-listen-0')),
      '127.0.0.1:5432',
    );
    await _tapVisible(tester, find.byKey(const Key('forward-add')));
    await tester.enterText(
      find.byKey(const Key('forward-listen-1')),
      'localhost:5432',
    );
    await tester.enterText(
      find.byKey(const Key('forward-target-1')),
      'other.tailnet:5432',
    );
    await _tapVisible(tester, find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();
    expect(find.text('转发监听地址不能重复'), findsWidgets);
    expect(api.settingsPatches, isEmpty);

    await _tapVisible(tester, find.byKey(const Key('forward-delete-1')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('forward-row-1')), findsNothing);
    expect(
      tester.widget<Text>(find.byKey(const Key('forward-count'))).data,
      '1/64 条规则',
    );
    await _tapVisible(tester, find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();

    expect(api.settingsPatches.single, {
      'forwards': [
        {'listen': '127.0.0.1:5432', 'target': 'db.tailnet:5432'},
      ],
    });
    expect(find.byKey(const Key('forward-status-0')), findsOneWidget);
    expect(
      find.descendant(
        of: find.byKey(const Key('forward-status-0')),
        matching: find.text('监听中'),
      ),
      findsOneWidget,
    );
  });

  testWidgets('forward listener errors from status are shown', (tester) async {
    final api = FakeTailnetApi(
      status: testStatus(
        forwards: const [
          ForwardRule(listen: '127.0.0.1:5432', target: 'db.tailnet:5432'),
          ForwardRule(listen: '127.0.0.1:6379', target: 'redis.tailnet:6379'),
        ],
        forwardStatuses: const [
          ForwardStatus(
            listen: '127.0.0.1:5432',
            target: 'db.tailnet:5432',
            listening: false,
            error: 'port in use',
          ),
          ForwardStatus(
            listen: '127.0.0.1:6379',
            target: 'redis.tailnet:6379',
            listening: false,
          ),
        ],
      ),
      settings: testSettings(
        forwards: const [
          ForwardRule(listen: '127.0.0.1:5432', target: 'db.tailnet:5432'),
          ForwardRule(listen: '127.0.0.1:6379', target: 'redis.tailnet:6379'),
        ],
      ),
    );
    await _openSettings(tester, api: api);

    expect(find.byKey(const Key('forward-row-0')), findsOneWidget);
    expect(find.byKey(const Key('forward-row-1')), findsOneWidget);
    expect(find.byKey(const Key('forward-error-0')), findsOneWidget);
    expect(find.textContaining('port in use'), findsOneWidget);
    expect(find.byKey(const Key('forward-status-1')), findsOneWidget);
    expect(find.byKey(const Key('forward-list-scroll')), findsOneWidget);
    await tester.drag(
      find.byKey(const Key('forward-list-scroll')),
      const Offset(0, -80),
    );
    await tester.pumpAndSettle();
  });

  testWidgets(
    'proxy auth validates, toggles visibility and saves credentials',
    (tester) async {
      final api = FakeTailnetApi();
      await _openSettings(tester, api: api);

      expect(find.byKey(const Key('proxy-auth-username')), findsNothing);
      await _tapVisible(tester, find.byKey(const Key('proxy-auth-switch')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('proxy-auth-username')), findsOneWidget);
      expect(find.byKey(const Key('proxy-auth-password')), findsOneWidget);
      expect(find.byKey(const Key('proxy-auth-password-file')), findsOneWidget);
      expect(find.byKey(const Key('proxy-auth-hint')), findsOneWidget);

      await _tapVisible(tester, find.byKey(const Key('settings-save')));
      await tester.pumpAndSettle();
      expect(find.text('启用代理认证时必须填写用户名'), findsOneWidget);
      expect(find.byKey(const Key('proxy-auth-error')), findsOneWidget);
      expect(find.text('密码和密码文件至少填写一个'), findsOneWidget);
      expect(api.settingsPatches, isEmpty);

      await tester.enterText(
        find.byKey(const Key('proxy-auth-username')),
        'alice',
      );
      await tester.enterText(
        find.byKey(const Key('proxy-auth-password')),
        's3cret',
      );
      expect(
        tester
            .widget<TextField>(find.byKey(const Key('proxy-auth-password')))
            .obscureText,
        isTrue,
      );
      await _tapVisible(tester, find.byKey(const Key('proxy-auth-visible')));
      expect(
        tester
            .widget<TextField>(find.byKey(const Key('proxy-auth-password')))
            .obscureText,
        isFalse,
      );
      await _tapVisible(tester, find.byKey(const Key('settings-save')));
      await tester.pumpAndSettle();
      expect(api.settingsPatches.last, {
        'proxyAuth': {
          'username': 'alice',
          'password': 's3cret',
          'passwordFile': '',
        },
      });

      await tester.enterText(find.byKey(const Key('proxy-auth-password')), '');
      await tester.enterText(
        find.byKey(const Key('proxy-auth-password-file')),
        r'C:\tailnet\proxy-password.txt',
      );
      await _tapVisible(tester, find.byKey(const Key('settings-save')));
      await tester.pumpAndSettle();
      expect(api.settingsPatches.last, {
        'proxyAuth': {
          'username': 'alice',
          'password': '',
          'passwordFile': r'C:\tailnet\proxy-password.txt',
        },
      });

      await tester.enterText(
        find.byKey(const Key('proxy-auth-password')),
        'both',
      );
      final patchCount = api.settingsPatches.length;
      await _tapVisible(tester, find.byKey(const Key('settings-save')));
      await tester.pumpAndSettle();
      expect(find.text('密码和密码文件只能填写一个'), findsOneWidget);
      expect(api.settingsPatches, hasLength(patchCount));

      await tester.enterText(
        find.byKey(const Key('proxy-auth-password-file')),
        '',
      );
      await _tapVisible(tester, find.byKey(const Key('proxy-auth-switch')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('proxy-auth-username')), findsNothing);
      await _tapVisible(tester, find.byKey(const Key('settings-save')));
      await tester.pumpAndSettle();
      expect(api.settingsPatches.last, {
        'proxyAuth': {'username': '', 'password': '', 'passwordFile': ''},
      });
    },
  );

  testWidgets('use current default interface selects and saves it', (
    tester,
  ) async {
    final api = FakeTailnetApi(
      status: testStatus(interfaceName: 'Ethernet'),
      settings: testSettings(interfaceName: 'Ethernet'),
    );
    await _openSettings(tester, api: api);

    expect(
      tester
          .widget<Text>(find.byKey(const Key('settings-interface-value')))
          .data,
      'Ethernet · 10.0.0.8/24',
    );

    await _tapVisible(tester, find.byKey(const Key('interface-use-default')));
    await tester.pumpAndSettle();
    expect(
      tester
          .widget<Text>(find.byKey(const Key('settings-interface-value')))
          .data,
      'WLAN · 192.168.1.20/24',
    );
    expect(find.textContaining('已选择默认网卡 WLAN'), findsOneWidget);

    await _tapVisible(tester, find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();
    expect(api.settingsPatches.single, {'interfaceName': 'WLAN'});
  });

  testWidgets('desktop switches persist and launch-at-login handles errors', (
    tester,
  ) async {
    final api = FakeTailnetApi();
    final registry = FakeStartupRegistry();
    final harness = await pumpTailnetApp(
      tester,
      api: api,
      size: const Size(1280, 3600),
      startupRegistry: registry,
    );
    await tester.tap(find.byKey(const Key('nav-settings')));
    await tester.pumpAndSettle();

    registry.writeGate = Completer<void>();
    await _tapVisible(tester, find.byKey(const Key('launch-at-login-switch')));
    await tester.pump();
    expect(
      tester
          .widget<Switch>(find.byKey(const Key('launch-at-login-switch')))
          .onChanged,
      isNull,
    );
    registry.writeGate!.complete();
    await tester.pumpAndSettle();
    expect(registry.writes.single, (
      enabled: true,
      executablePath: r'C:\Program Files\tailnet\tailnet.exe',
    ));
    expect(
      tester
          .widget<Switch>(find.byKey(const Key('launch-at-login-switch')))
          .value,
      isTrue,
    );
    expect(harness.preferencesStore.value.launchAtLogin, isTrue);

    await _tapVisible(tester, find.byKey(const Key('launch-at-login-switch')));
    await tester.pumpAndSettle();
    expect(registry.writes.last.enabled, isFalse);
    expect(
      tester
          .widget<Switch>(find.byKey(const Key('launch-at-login-switch')))
          .value,
      isFalse,
    );

    registry.writeError = const StartupRegistryException('registry denied');
    await _tapVisible(tester, find.byKey(const Key('launch-at-login-switch')));
    await tester.pumpAndSettle();
    expect(find.textContaining('registry denied'), findsOneWidget);
    expect(
      tester
          .widget<Switch>(find.byKey(const Key('launch-at-login-switch')))
          .value,
      isFalse,
    );

    registry.writeError = null;
    await _tapVisible(tester, find.byKey(const Key('start-minimized-switch')));
    await tester.pumpAndSettle();
    expect(harness.preferencesStore.value.startMinimized, isTrue);
    expect(
      tester
          .widget<Switch>(find.byKey(const Key('start-minimized-switch')))
          .value,
      isTrue,
    );
    expect(find.byKey(const Key('settings-auto-open-auth')), findsNothing);
    expect(find.text('自动打开登录链接'), findsNothing);
  });

  testWidgets(
    'open log and config directories run asynchronously with errors',
    (tester) async {
      final api = FakeTailnetApi(
        status: testStatus(
          dataDir: r'C:\Users\test\AppData\Roaming\tailnet',
          configPath:
              r'C:\Users\test\AppData\Roaming\tailnet-custom\config.json',
        ),
        settings: testSettings(
          dataDir: r'C:\Users\test\AppData\Roaming\tailnet',
          configPath:
              r'C:\Users\test\AppData\Roaming\tailnet-custom\config.json',
        ),
      );
      final gate = Completer<void>();
      final opened = <String>[];
      var fail = false;
      await pumpTailnetApp(
        tester,
        api: api,
        size: const Size(1280, 3600),
        directoryOpener: (path) async {
          if (fail) {
            throw StateError('explorer failed');
          }
          opened.add(path);
          await gate.future;
        },
      );
      await tester.tap(find.byKey(const Key('nav-settings')));
      await tester.pumpAndSettle();

      await _tapVisible(tester, find.byKey(const Key('settings-open-logs')));
      await tester.pump();
      expect(find.text('打开中…'), findsOneWidget);
      gate.complete();
      await tester.pumpAndSettle();
      expect(opened, [r'C:\Users\test\AppData\Roaming\tailnet']);
      expect(find.text('已打开日志目录'), findsOneWidget);

      fail = true;
      await _tapVisible(tester, find.byKey(const Key('settings-open-config')));
      await tester.pumpAndSettle();
      expect(find.textContaining('explorer failed'), findsOneWidget);
    },
  );

  testWidgets('sensitive save prompts for the administrator password', (
    tester,
  ) async {
    final api = FakeTailnetApi()
      ..adminSession = false
      ..passwordConfigured = true
      ..adminPassword = 'secret-pass';
    await _openSettings(tester, api: api);

    await _tapVisible(tester, find.byKey(const Key('allow-public-switch')));
    await _tapVisible(tester, find.byKey(const Key('settings-save')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('admin-password-dialog')), findsOneWidget);
    expect(api.settingsPatches, isEmpty);

    await tester.enterText(
      find.byKey(const Key('admin-password-field')),
      'secret-pass',
    );
    await tester.tap(find.byKey(const Key('admin-password-submit')));
    await tester.pumpAndSettle();
    expect(api.unlockCalls, 1);
    expect(api.settingsPatches.single, {'allowPublic': true});
    expect(find.byKey(const Key('admin-password-dialog')), findsNothing);
  });

  testWidgets(
    'first sensitive save creates a confirmed administrator password',
    (tester) async {
      final api = FakeTailnetApi()
        ..adminSession = false
        ..passwordConfigured = false;
      await _openSettings(tester, api: api);

      await _tapVisible(tester, find.byKey(const Key('accept-routes-switch')));
      await _tapVisible(tester, find.byKey(const Key('settings-save')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('admin-password-dialog')), findsOneWidget);
      expect(
        find.byKey(const Key('admin-password-confirm-field')),
        findsOneWidget,
      );

      await tester.enterText(
        find.byKey(const Key('admin-password-field')),
        'new-admin-password',
      );
      await tester.enterText(
        find.byKey(const Key('admin-password-confirm-field')),
        'new-admin-password',
      );
      await tester.tap(find.byKey(const Key('admin-password-submit')));
      await tester.pumpAndSettle();
      expect(api.setupCalls, 1);
      expect(api.adminPassword, 'new-admin-password');
      expect(api.settingsPatches.single, {'acceptRoutes': true});
    },
  );

  testWidgets('security reset requires RESET confirmation and clears config', (
    tester,
  ) async {
    final api = FakeTailnetApi()..adminSession = false;
    await _openSettings(tester, api: api);

    await _tapVisible(tester, find.byKey(const Key('security-reset-button')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('security-reset-dialog')), findsOneWidget);
    await tester.enterText(
      find.byKey(const Key('security-reset-confirm-field')),
      'reset',
    );
    await tester.tap(find.byKey(const Key('security-reset-confirm')));
    await tester.pumpAndSettle();
    expect(api.resetCalls, 0);
    expect(find.byKey(const Key('security-reset-dialog')), findsOneWidget);

    await tester.enterText(
      find.byKey(const Key('security-reset-confirm-field')),
      'RESET',
    );
    await tester.tap(find.byKey(const Key('security-reset-confirm')));
    await tester.pumpAndSettle();
    expect(api.resetCalls, 1);
    expect(
      tester
          .widget<Text>(find.byKey(const Key('settings-interface-value')))
          .data,
      '未选择允许网卡（全部黑名单，仅控制 API）',
    );
    expect(find.textContaining('安全数据已重置'), findsOneWidget);
  });
}
