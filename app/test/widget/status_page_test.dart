import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:prism_ui/prism_ui.dart' show Switch;
import 'package:tailnet/src/core/api.dart';
import 'package:tailnet/src/models/models.dart';

import '../support/fake_tailnet_api.dart';
import '../support/test_app.dart';

void main() {
  testWidgets('connected status shows addresses, DNS, proxy and health', (
    tester,
  ) async {
    final api = FakeTailnetApi(
      status: testStatus(
        controlUrl: 'https://control.example.com',
        health: const ['warn one'],
        routes: const ['10.0.0.0/8'],
      ),
    );
    await pumpTailnetApp(tester, api: api);

    expect(
      find.descendant(
        of: find.byKey(const Key('status-state')),
        matching: find.text('已连接'),
      ),
      findsOneWidget,
    );
    expect(
      tester.widget<Text>(find.byKey(const Key('status-addresses'))).data,
      '100.64.0.1\nfd7a:115c:a1e0::1',
    );
    expect(
      tester.widget<Text>(find.byKey(const Key('status-magicdns'))).data,
      'tail1234.ts.net',
    );
    expect(
      tester.widget<Text>(find.byKey(const Key('status-interface'))).data,
      'WLAN',
    );
    expect(
      tester.widget<Text>(find.byKey(const Key('status-proxy'))).data,
      '127.0.0.1:7891',
    );
    expect(
      tester.widget<Text>(find.byKey(const Key('status-control-url'))).data,
      'https://control.example.com',
    );
    expect(find.text('监听中'), findsOneWidget);
    expect(find.text('warn one'), findsOneWidget);
    expect(find.text('10.0.0.0/8'), findsOneWidget);
    expect(find.byKey(const Key('status-logout-button')), findsOneWidget);
  });

  testWidgets('needs_login shows login button and auth URL actions', (
    tester,
  ) async {
    const authUrl = 'https://login.tailscale.com/a/abc';
    final api = FakeTailnetApi(
      status: testStatus(
        state: CoreState.needsLogin,
        backendState: 'NeedsLogin',
        online: false,
        proxyListening: false,
        authUrl: authUrl,
      ),
    );
    final harness = await pumpTailnetApp(tester, api: api);

    expect(
      find.descendant(
        of: find.byKey(const Key('status-state')),
        matching: find.text('需要登录'),
      ),
      findsOneWidget,
    );
    expect(find.byKey(const Key('status-login-button')), findsOneWidget);
    expect(
      tester.widget<Text>(find.byKey(const Key('status-auth-url'))).data,
      authUrl,
    );
    expect(harness.opened, [authUrl]);

    await tester.ensureVisible(find.byKey(const Key('status-copy-auth-url')));
    await tester.tap(find.byKey(const Key('status-copy-auth-url')));
    await tester.pump();
    expect(harness.copied, [authUrl]);

    harness.opened.clear();
    await tester.tap(find.byKey(const Key('status-open-auth-url')));
    await tester.pump();
    expect(harness.opened, [authUrl]);

    await tester.ensureVisible(find.byKey(const Key('status-login-button')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('status-login-button')));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 50));
    expect(api.loginCalls, 1);
  });

  testWidgets('failed status shows error banner, health warnings and items', (
    tester,
  ) async {
    final api = FakeTailnetApi(
      status: testStatus(
        state: CoreState.failed,
        backendState: 'Stopped',
        error: 'bind interface failed',
        interfaceAvailable: false,
        interfaceError: 'adapter gone',
        proxyListening: false,
        health: const ['warn alpha', 'warn beta'],
        online: false,
      ),
    );
    await pumpTailnetApp(tester, api: api);

    expect(
      find.descendant(
        of: find.byKey(const Key('status-state')),
        matching: find.text('失败'),
      ),
      findsOneWidget,
    );
    expect(find.byKey(const Key('status-error-banner')), findsOneWidget);
    expect(find.textContaining('bind interface failed'), findsOneWidget);
    expect(find.byKey(const Key('network-binding-banner')), findsOneWidget);
    expect(find.text('warn alpha'), findsOneWidget);
    expect(find.text('warn beta'), findsOneWidget);
    expect(find.byKey(const Key('status-health-item-0')), findsOneWidget);
    expect(find.byKey(const Key('status-health-item-1')), findsOneWidget);
    expect(find.byKey(const Key('status-login-button')), findsNothing);
    expect(find.byKey(const Key('status-logout-button')), findsNothing);
  });

  testWidgets('logout confirms before calling the API', (tester) async {
    final api = FakeTailnetApi();
    await pumpTailnetApp(tester, api: api);

    await tester.tap(find.byKey(const Key('status-logout-button')));
    await tester.pumpAndSettle();
    expect(find.text('退出登录'), findsWidgets);
    expect(api.logoutCalls, 0);

    await tester.tap(find.byKey(const Key('logout-cancel')));
    await tester.pumpAndSettle();
    expect(api.logoutCalls, 0);

    await tester.tap(find.byKey(const Key('status-logout-button')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('logout-confirm')));
    await tester.pumpAndSettle();
    expect(api.logoutCalls, 1);
  });

  testWidgets('needs_approval shows its label and guidance', (tester) async {
    final api = FakeTailnetApi(
      status: testStatus(
        state: CoreState.needsApproval,
        backendState: 'NeedsMachineAuth',
        online: false,
        proxyListening: false,
      ),
    );
    await pumpTailnetApp(tester, api: api);

    expect(
      find.descendant(
        of: find.byKey(const Key('status-state')),
        matching: find.text('需要审批'),
      ),
      findsOneWidget,
    );
    expect(find.textContaining('等待管理员'), findsOneWidget);
    expect(find.byKey(const Key('status-approval-guidance')), findsOneWidget);
    expect(find.byKey(const Key('status-login-button')), findsNothing);
  });

  testWidgets('auth URL auto-opens once and stays clickable', (tester) async {
    const authUrl = 'https://login.tailscale.com/a/auto-open';
    final api = FakeTailnetApi(
      status: testStatus(
        state: CoreState.needsLogin,
        backendState: 'NeedsLogin',
        online: false,
        proxyListening: false,
        authUrl: authUrl,
      ),
    );
    final harness = await pumpTailnetApp(tester, api: api);

    expect(harness.opened, [authUrl]);
    expect(find.byKey(const Key('status-auto-open-auth')), findsOneWidget);
    expect(find.byKey(const Key('status-approval-guidance')), findsNothing);

    harness.opened.clear();
    await tester.tap(find.byKey(const Key('status-auth-url')));
    await tester.pump();
    expect(harness.opened, [authUrl]);
  });

  testWidgets(
    'auto-open deduplicates, opens new URLs and resets after running',
    (tester) async {
      const firstUrl = 'https://login.tailscale.com/a/first';
      const secondUrl = 'https://login.tailscale.com/a/second';
      final api = FakeTailnetApi(
        status: testStatus(
          state: CoreState.needsLogin,
          backendState: 'NeedsLogin',
          online: false,
          proxyListening: false,
          authUrl: firstUrl,
        ),
      );
      final harness = await pumpTailnetApp(tester, api: api);
      expect(harness.opened, [firstUrl]);

      await tester.tap(find.byKey(const Key('status-refresh')));
      await tester.pumpAndSettle();
      expect(harness.opened, [firstUrl]);

      api.status = api.status.copyWith(authUrl: secondUrl);
      await tester.tap(find.byKey(const Key('status-refresh')));
      await tester.pumpAndSettle();
      expect(harness.opened, [firstUrl, secondUrl]);

      api.status = testStatus(state: CoreState.running, authUrl: secondUrl);
      await tester.tap(find.byKey(const Key('status-refresh')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('status-auth-url')), findsNothing);
      expect(find.byKey(const Key('status-login-button')), findsNothing);
      expect(find.byKey(const Key('status-logout-button')), findsOneWidget);

      api.status = testStatus(
        state: CoreState.needsLogin,
        backendState: 'NeedsLogin',
        online: false,
        proxyListening: false,
        authUrl: secondUrl,
      );
      await tester.tap(find.byKey(const Key('status-refresh')));
      await tester.pumpAndSettle();
      expect(harness.opened, [firstUrl, secondUrl, secondUrl]);
    },
  );

  testWidgets('auto-open can be disabled and enabled from the login panel', (
    tester,
  ) async {
    const authUrl = 'https://login.tailscale.com/a/toggle';
    final api = FakeTailnetApi(
      status: testStatus(
        state: CoreState.needsLogin,
        backendState: 'NeedsLogin',
        online: false,
        proxyListening: false,
        authUrl: authUrl,
      ),
    );
    final harness = await pumpTailnetApp(
      tester,
      api: api,
      initialPreferences: const AppPreferences(autoOpenAuthUrl: false),
    );
    expect(harness.opened, isEmpty);
    expect(
      tester
          .widget<Switch>(find.byKey(const Key('status-auto-open-auth')))
          .value,
      isFalse,
    );

    await tester.ensureVisible(find.byKey(const Key('status-auto-open-auth')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('status-auto-open-auth')));
    await tester.pumpAndSettle();
    expect(harness.opened, [authUrl]);
    expect(harness.preferencesStore.value.autoOpenAuthUrl, isTrue);
    expect(
      tester
          .widget<Switch>(find.byKey(const Key('status-auto-open-auth')))
          .value,
      isTrue,
    );

    await tester.ensureVisible(find.byKey(const Key('status-refresh')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('status-refresh')));
    await tester.pumpAndSettle();
    expect(harness.opened, [authUrl]);
  });

  testWidgets('status shows health summary and proxy protocols', (
    tester,
  ) async {
    final api = FakeTailnetApi();
    await pumpTailnetApp(tester, api: api);

    expect(find.byKey(const Key('status-health-summary')), findsOneWidget);
    final summary = tester
        .widget<Text>(find.byKey(const Key('status-health-summary')))
        .data!;
    expect(summary, contains('v0.1.0'));
    expect(summary, contains('http/socks5'));
  });

  testWidgets('health endpoint failure is shown without hiding status', (
    tester,
  ) async {
    final api = FakeTailnetApi()
      ..fetchHealthError = const ApiException('health unavailable');
    await pumpTailnetApp(tester, api: api);

    expect(find.byKey(const Key('status-health-summary')), findsOneWidget);
    expect(find.byKey(const Key('status-health-error')), findsOneWidget);
    expect(find.textContaining('health unavailable'), findsOneWidget);
    expect(
      find.descendant(
        of: find.byKey(const Key('status-state')),
        matching: find.text('已连接'),
      ),
      findsOneWidget,
    );
  });
}
