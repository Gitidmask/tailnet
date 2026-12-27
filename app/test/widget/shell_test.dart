import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:tailnet/src/core/sidecar.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/providers.dart';

import '../support/fake_tailnet_api.dart';
import '../support/test_app.dart';

void main() {
  testWidgets('sidebar switches between status, devices and settings', (
    tester,
  ) async {
    await pumpTailnetApp(tester);

    expect(find.byKey(const Key('status-page')), findsOneWidget);
    expect(find.byKey(const Key('sidebar-status')), findsOneWidget);
    expect(
      tester.widget<Text>(find.byKey(const Key('sidebar-status'))).data,
      '已连接',
    );
    expect(
      tester.widget<Text>(find.byKey(const Key('sidebar-proxy'))).data,
      '127.0.0.1:7891',
    );

    await tester.tap(find.byKey(const Key('nav-devices')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('devices-page')), findsOneWidget);
    expect(find.byKey(const Key('status-page')), findsNothing);

    await tester.tap(find.byKey(const Key('nav-settings')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('settings-page')), findsOneWidget);

    await tester.tap(find.byKey(const Key('nav-status')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('status-page')), findsOneWidget);
  });

  testWidgets('first run without interface opens settings with prompt', (
    tester,
  ) async {
    final api = FakeTailnetApi(
      status: testStatus(state: CoreState.unconfigured, interfaceName: ''),
      settings: testSettings(interfaceName: ''),
    );
    await pumpTailnetApp(tester, api: api);

    expect(find.byKey(const Key('settings-page')), findsOneWidget);
    expect(find.byKey(const Key('settings-interface-warning')), findsOneWidget);
    expect(find.text('尚未选择网卡'), findsOneWidget);

    await tester.tap(find.byKey(const Key('nav-status')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('status-onboarding')), findsOneWidget);

    await tester.tap(find.byKey(const Key('status-go-settings')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('settings-page')), findsOneWidget);
  });

  testWidgets(
    'network binding banner shows when the interface is unavailable',
    (tester) async {
      final api = FakeTailnetApi(
        status: testStatus(
          state: CoreState.failed,
          error: 'interface WLAN is down',
          interfaceAvailable: false,
          interfaceError: 'adapter down',
          proxyListening: false,
        ),
      );
      await pumpTailnetApp(tester, api: api);

      expect(find.byKey(const Key('network-binding-banner')), findsOneWidget);
      expect(find.textContaining('adapter down'), findsWidgets);
      expect(find.byKey(const Key('status-error-banner')), findsOneWidget);

      await tester.tap(find.byKey(const Key('banner-go-settings')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('settings-page')), findsOneWidget);
    },
  );

  testWidgets('startup failure page shows details and retries', (tester) async {
    final api = FakeTailnetApi();
    var attempts = 0;
    await pumpTailnetApp(
      tester,
      api: api,
      starter: () async {
        attempts++;
        if (attempts == 1) {
          throw const SidecarStartException(
            '启动 tailnet-core 失败：系统找不到指定的文件',
            stderrTail: 'fatal: cannot bind adapter',
            logPath: 'C:/data/tailnet-core.stderr.log',
          );
        }
        return SidecarSession(api: api, stop: () async {});
      },
    );

    expect(find.byKey(const Key('startup-error-page')), findsOneWidget);
    expect(find.text('tailnet 无法启动'), findsOneWidget);
    expect(find.textContaining('系统找不到指定的文件'), findsOneWidget);
    expect(find.text('fatal: cannot bind adapter'), findsOneWidget);
    expect(find.text('C:/data/tailnet-core.stderr.log'), findsOneWidget);

    await tester.tap(find.byKey(const Key('startup-retry')));
    await tester.pump();
    await tester.pump();
    await tester.pumpAndSettle();

    expect(attempts, 2);
    expect(find.byKey(const Key('startup-error-page')), findsNothing);
    expect(find.byKey(const Key('status-page')), findsOneWidget);
  });

  testWidgets('title bar buttons and drag area drive the window controller', (
    tester,
  ) async {
    final window = FakeWindowController();
    await pumpTailnetApp(tester, window: window);

    await tester.tap(find.byKey(const Key('titlebar-minimize')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('titlebar-maximize')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('titlebar-close')));
    await tester.pump();
    expect(
      window.calls,
      containsAll(['minimize', 'toggleMaximize', 'closeToTray']),
    );

    window.maximized.value = true;
    await tester.pump();
    final maximizeIcon = tester.widget<IconTheme>(
      find.descendant(
        of: find.byKey(const Key('titlebar-maximize')),
        matching: find.byType(IconTheme),
      ),
    );
    expect(maximizeIcon.data.size, 10);

    final dragArea = find.byKey(const Key('titlebar-drag-area'));
    await tester.tap(dragArea);
    await tester.pump(const Duration(milliseconds: 100));
    await tester.tap(dragArea);
    await tester.pumpAndSettle();
    expect(window.calls.where((call) => call == 'toggleMaximize').length, 2);
    await tester.drag(dragArea, const Offset(40, 0));
    await tester.pumpAndSettle();
    expect(window.calls, contains('startDragging'));
  });

  testWidgets('tray tooltip reflects connection state', (tester) async {
    final tray = FakeTrayController();
    await pumpTailnetApp(tester, tray: tray);
    expect(tray.tooltips, contains('tailnet · 已连接'));
  });
}
