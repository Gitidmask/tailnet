import 'package:flutter_test/flutter_test.dart';
import 'package:tray_manager/tray_manager.dart';
import 'package:tailnet/src/desktop/tray_controller.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/app_state.dart';

class _FakeTrayBackend implements TrayBackend {
  final List<TrayListener> listeners = [];
  final List<String> icons = [];
  final List<String> tooltips = [];
  final List<Menu> menus = [];
  int popUps = 0;
  bool destroyed = false;

  @override
  void addListener(TrayListener listener) => listeners.add(listener);

  @override
  void removeListener(TrayListener listener) => listeners.remove(listener);

  @override
  Future<void> setIcon(String iconPath) async => icons.add(iconPath);

  @override
  Future<void> setToolTip(String toolTip) async => tooltips.add(toolTip);

  @override
  Future<void> setContextMenu(Menu menu) async => menus.add(menu);

  @override
  Future<void> popUpContextMenu() async => popUps++;

  @override
  Future<void> destroy() async => destroyed = true;
}

void main() {
  group('tray presentation mapping', () {
    test('maps unconfigured, needs_login, running and failed states', () {
      final unconfigured = trayPresentationFor(CoreState.unconfigured);
      expect(unconfigured.visualState, TrayVisualState.unconfigured);
      expect(unconfigured.iconAsset, trayUnconfiguredIcon);
      expect(unconfigured.tooltip, 'tailnet · 未配置');
      expect(unconfigured.statusLabel, '未配置');

      final needsLogin = trayPresentationFor(CoreState.needsLogin);
      expect(needsLogin.visualState, TrayVisualState.needsLogin);
      expect(needsLogin.iconAsset, trayNeedsLoginIcon);
      expect(needsLogin.tooltip, 'tailnet · 需要登录');

      final running = trayPresentationFor(CoreState.running);
      expect(running.visualState, TrayVisualState.running);
      expect(running.iconAsset, trayRunningIcon);
      expect(running.tooltip, 'tailnet · 已连接');

      final failed = trayPresentationFor(CoreState.failed);
      expect(failed.visualState, TrayVisualState.failed);
      expect(failed.iconAsset, trayFailedIcon);
      expect(failed.tooltip, 'tailnet · 失败');
    });

    test('maps approval, stopped, starting and startup failure safely', () {
      final approval = trayPresentationFor(CoreState.needsApproval);
      expect(approval.visualState, TrayVisualState.needsLogin);
      expect(approval.iconAsset, trayNeedsLoginIcon);
      expect(approval.statusLabel, '需要审批');

      final stopped = trayPresentationFor(CoreState.stopped);
      expect(stopped.visualState, TrayVisualState.unconfigured);
      expect(stopped.tooltip, 'tailnet · 已停止');

      expect(trayPresentationFor(CoreState.starting).tooltip, 'tailnet · 启动中');
      expect(
        trayPresentationForState(const AppState.starting()).tooltip,
        'tailnet · 启动中',
      );
      final startupFailed = trayPresentationForState(
        AppState.failed(error: 'boom'),
      );
      expect(startupFailed.visualState, TrayVisualState.failed);
      expect(startupFailed.tooltip, 'tailnet · 启动失败');
    });

    test('menu includes disabled status, show, settings and quit', () {
      final presentation = trayPresentationFor(CoreState.running);
      final entries = trayMenuFor(presentation);
      final status = entries.firstWhere(
        (entry) => entry.action == TrayMenuAction.status && !entry.separator,
      );
      expect(status.label, '状态：已连接');
      expect(status.disabled, isTrue);
      expect(
        entries.where((entry) => !entry.separator).map((entry) => entry.label),
        containsAll(['状态：已连接', '显示主窗口', '打开设置', '退出']),
      );
      expect(
        entries.firstWhere((e) => e.action == TrayMenuAction.quit).disabled,
        isFalse,
      );
    });
  });

  group('AppTrayController', () {
    test('applies icon, tooltip and menu and dispatches callbacks', () async {
      final backend = _FakeTrayBackend();
      final calls = <String>[];
      final controller = await AppTrayController.initialize(
        backend: backend,
        onShow: () async => calls.add('show'),
        onSettings: () async => calls.add('settings'),
        onQuit: () async => calls.add('quit'),
      );
      expect(controller, isNotNull);
      expect(backend.listeners, [controller]);
      expect(backend.icons, [trayUnconfiguredIcon]);
      expect(backend.tooltips, ['tailnet · 未配置']);
      expect(backend.menus, hasLength(1));
      expect(backend.menus.last.getMenuItem('status')?.disabled, isTrue);
      expect(backend.menus.last.getMenuItem('show')?.label, '显示主窗口');
      expect(backend.menus.last.getMenuItem('settings')?.label, '打开设置');
      expect(backend.menus.last.getMenuItem('quit')?.label, '退出');

      await controller!.applyPresentation(
        trayPresentationFor(CoreState.needsLogin),
      );
      expect(backend.icons.last, trayNeedsLoginIcon);
      expect(backend.tooltips.last, 'tailnet · 需要登录');
      expect(backend.menus.last.getMenuItem('status')?.label, '状态：需要登录');
      final menuCount = backend.menus.length;
      await controller.applyPresentation(
        trayPresentationFor(CoreState.needsLogin),
      );
      expect(backend.menus.length, menuCount);

      controller.onTrayIconMouseDown();
      controller.onTrayIconRightMouseDown();
      controller.onTrayMenuItemClick(MenuItem(key: 'show', label: '显示主窗口'));
      controller.onTrayMenuItemClick(MenuItem(key: 'settings', label: '打开设置'));
      controller.onTrayMenuItemClick(MenuItem(key: 'quit', label: '退出'));
      controller.onTrayMenuItemClick(
        MenuItem(key: 'status', label: '状态：需要登录', disabled: true),
      );
      await Future<void>.delayed(Duration.zero);
      expect(backend.popUps, 1);
      expect(calls, ['show', 'show', 'settings', 'quit']);

      await controller.destroy();
      expect(backend.listeners, isEmpty);
      expect(backend.destroyed, isTrue);
    });
  });
}
