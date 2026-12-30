import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:prism_ui/prism_ui.dart' show Card;
import 'package:tailnet/src/core/sidecar.dart';
import 'package:tailnet/src/desktop/tray_controller.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/providers.dart';
import 'package:tailnet/src/ui/widgets/common.dart' show PageHeader;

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
    expect(find.text('尚未选择允许网卡'), findsOneWidget);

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

  testWidgets('tray presentation changes with status state', (tester) async {
    final tray = FakeTrayController();
    final api = FakeTailnetApi(
      status: testStatus(
        state: CoreState.needsLogin,
        backendState: 'NeedsLogin',
        online: false,
        proxyListening: false,
      ),
    );
    await pumpTailnetApp(tester, api: api, tray: tray);
    expect(tray.presentations.last.tooltip, 'tailnet · 需要登录');
    expect(tray.presentations.last.iconAsset, trayNeedsLoginIcon);

    api.status = testStatus(
      state: CoreState.failed,
      backendState: 'Stopped',
      error: 'bind failed',
      online: false,
      proxyListening: false,
    );
    await tester.tap(find.byKey(const Key('status-refresh')));
    await tester.pumpAndSettle();
    expect(tray.presentations.last.tooltip, 'tailnet · 失败');
    expect(tray.presentations.last.iconAsset, trayFailedIcon);

    api.status = testStatus(state: CoreState.running);
    await tester.tap(find.byKey(const Key('status-refresh')));
    await tester.pumpAndSettle();
    expect(tray.presentations.last.tooltip, 'tailnet · 已连接');
    expect(tray.presentations.last.iconAsset, trayRunningIcon);
  });

  testWidgets('startup failure updates tray to failed presentation', (
    tester,
  ) async {
    final tray = FakeTrayController();
    await pumpTailnetApp(
      tester,
      starterError: const SidecarStartException('core missing'),
      tray: tray,
    );
    expect(tray.presentations.last.tooltip, 'tailnet · 启动失败');
    expect(tray.presentations.last.visualState, TrayVisualState.failed);
  });

  testWidgets('all pages fit at the 920x640 minimum size', (tester) async {
    final api = FakeTailnetApi(
      status: testStatus(
        peers: [
          Peer.fromJson({
            'hostname':
                'a-very-long-peer-hostname-that-needs-ellipsis.example.ts.net',
            'os': 'windows',
            'online': true,
            'addresses': ['100.64.0.2', 'fd7a:115c:a1e0::2'],
            'rxBytes': 2048,
            'txBytes': 1048576,
            'lastSeen': '2026-12-27T10:00:00Z',
            'exitNodeOption': true,
          }),
        ],
        health: const ['health warning with a long message that should wrap'],
        routes: const ['10.0.0.0/8', '192.168.0.0/16'],
      ),
    );
    await pumpTailnetApp(tester, api: api, size: const Size(920, 640));
    expect(tester.takeException(), isNull);

    await tester.tap(find.byKey(const Key('nav-devices')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('devices-page')), findsOneWidget);
    expect(tester.takeException(), isNull);

    await tester.tap(find.byKey(const Key('nav-settings')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('settings-page')), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('populated forms and pickers fit at 920x640', (tester) async {
    final api = FakeTailnetApi(
      status: testStatus(
        peers: [
          Peer.fromJson({
            'id': 'node-long',
            'hostname': 'a-very-long-exit-node-hostname-that-needs-ellipsis.example.ts.net',
            'os': 'windows',
            'online': true,
            'exitNodeOption': true,
            'addresses': ['100.64.0.2', 'fd7a:115c:a1e0::2'],
            'rxBytes': 2048,
            'txBytes': 1048576,
            'lastSeen': '2026-12-27T10:00:00Z',
          }),
        ],
        forwards: const [
          ForwardRule(listen: '127.0.0.1:5432', target: 'db.tailnet:5432'),
          ForwardRule(listen: '127.0.0.1:6379', target: 'redis.tailnet:6379'),
          ForwardRule(listen: '[::1]:8080', target: 'web.tailnet:8080'),
        ],
        proxyAuth: const ProxyAuthConfig(
          username: 'a-very-long-username-for-layout-testing',
          password: 'secret',
          passwordFile: '',
        ),
        configPath: r'C:\Users\someone-with-a-long-name\AppData\Roaming\tailnet-custom\config.json',
        dataDir: r'C:\Users\someone-with-a-long-name\AppData\Roaming\tailnet',
      ),
      settings: testSettings(
        forwards: const [
          ForwardRule(listen: '127.0.0.1:5432', target: 'db.tailnet:5432'),
          ForwardRule(listen: '127.0.0.1:6379', target: 'redis.tailnet:6379'),
          ForwardRule(listen: '[::1]:8080', target: 'web.tailnet:8080'),
        ],
        proxyAuth: const ProxyAuthConfig(
          username: 'a-very-long-username-for-layout-testing',
          password: 'secret',
          passwordFile: '',
        ),
        configPath: r'C:\Users\someone-with-a-long-name\AppData\Roaming\tailnet-custom\config.json',
        dataDir: r'C:\Users\someone-with-a-long-name\AppData\Roaming\tailnet',
      ),
    );
    await pumpTailnetApp(tester, api: api, size: const Size(920, 640));
    expect(tester.takeException(), isNull);

    await tester.tap(find.byKey(const Key('nav-devices')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('exit-node-dropdown')));
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    await tester.tap(find.byKey(const Key('exit-option-none')));
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);

    await tester.tap(find.byKey(const Key('nav-settings')));
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    await tester.ensureVisible(find.byKey(const Key('settings-open-logs')));
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
  });

  testWidgets('all pages align cards and titles to 16px page margins', (
    tester,
  ) async {
    await pumpTailnetApp(tester, size: const Size(1240, 1800));
    for (final page in [
      (key: 'status-page', title: '状态', nav: null),
      (key: 'devices-page', title: '设备', nav: 'nav-devices'),
      (key: 'settings-page', title: '设置', nav: 'nav-settings'),
    ]) {
      final nav = page.nav;
      if (nav != null) {
        await tester.tap(find.byKey(Key(nav)));
        await tester.pumpAndSettle();
      }
      final pageFinder = find.byKey(Key(page.key));
      final pageRect = tester.getRect(pageFinder);
      final titleRect = tester.getRect(
        find.descendant(
          of: find.byType(PageHeader),
          matching: find.text(page.title),
        ),
      );
      expect(
        titleRect.left - pageRect.left,
        closeTo(16, 0.01),
        reason: '${page.key} title margin',
      );
      final cards = find.descendant(
        of: pageFinder,
        matching: find.byType(Card),
      );
      final count = cards.evaluate().length;
      expect(count, greaterThan(0), reason: '${page.key} cards');
      for (var index = 0; index < count; index++) {
        final rect = tester.getRect(cards.at(index));
        expect(
          rect.left - pageRect.left,
          closeTo(16, 0.01),
          reason: '${page.key} card $index left margin',
        );
        expect(
          pageRect.right - rect.right,
          closeTo(16, 0.01),
          reason: '${page.key} card $index right margin',
        );
      }
    }
  });
}
