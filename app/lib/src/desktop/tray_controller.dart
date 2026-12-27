// ignore_for_file: prefer_initializing_formals

import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:tray_manager/tray_manager.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/app_state.dart';

enum TrayVisualState { unconfigured, needsLogin, running, failed }

const trayUnconfiguredIcon = 'assets/tray_unconfigured.ico';
const trayNeedsLoginIcon = 'assets/tray_needs_login.ico';
const trayRunningIcon = 'assets/tray_running.ico';
const trayFailedIcon = 'assets/tray_failed.ico';

@immutable
class TrayPresentation {
  const TrayPresentation({
    required this.visualState,
    required this.statusLabel,
    required this.tooltip,
    required this.iconAsset,
  });

  final TrayVisualState visualState;
  final String statusLabel;
  final String tooltip;
  final String iconAsset;

  @override
  bool operator ==(Object other) {
    return identical(this, other) ||
        other is TrayPresentation &&
            other.visualState == visualState &&
            other.statusLabel == statusLabel &&
            other.tooltip == tooltip &&
            other.iconAsset == iconAsset;
  }

  @override
  int get hashCode => Object.hash(visualState, statusLabel, tooltip, iconAsset);
}

enum TrayMenuAction { status, show, settings, quit }

@immutable
class TrayMenuEntry {
  const TrayMenuEntry.action(this.action, this.label)
    : disabled = true,
      separator = false;

  const TrayMenuEntry.show(this.label)
    : action = TrayMenuAction.show,
      disabled = false,
      separator = false;

  const TrayMenuEntry.settings(this.label)
    : action = TrayMenuAction.settings,
      disabled = false,
      separator = false;

  const TrayMenuEntry.quit(this.label)
    : action = TrayMenuAction.quit,
      disabled = false,
      separator = false;

  const TrayMenuEntry.separator()
    : action = TrayMenuAction.status,
      label = '',
      disabled = true,
      separator = true;

  final TrayMenuAction action;
  final String label;
  final bool disabled;
  final bool separator;
}

TrayPresentation trayPresentationForState(AppState state) {
  if (state.phase == AppPhase.failed) {
    return const TrayPresentation(
      visualState: TrayVisualState.failed,
      statusLabel: '启动失败',
      tooltip: 'tailnet · 启动失败',
      iconAsset: trayFailedIcon,
    );
  }
  if (state.phase == AppPhase.starting && state.status == null) {
    return const TrayPresentation(
      visualState: TrayVisualState.unconfigured,
      statusLabel: '启动中',
      tooltip: 'tailnet · 启动中',
      iconAsset: trayUnconfiguredIcon,
    );
  }
  return trayPresentationFor(state.status?.state);
}

TrayPresentation trayPresentationFor(CoreState? state) {
  return switch (state) {
    CoreState.running => const TrayPresentation(
      visualState: TrayVisualState.running,
      statusLabel: '已连接',
      tooltip: 'tailnet · 已连接',
      iconAsset: trayRunningIcon,
    ),
    CoreState.needsLogin => const TrayPresentation(
      visualState: TrayVisualState.needsLogin,
      statusLabel: '需要登录',
      tooltip: 'tailnet · 需要登录',
      iconAsset: trayNeedsLoginIcon,
    ),
    CoreState.needsApproval => const TrayPresentation(
      visualState: TrayVisualState.needsLogin,
      statusLabel: '需要审批',
      tooltip: 'tailnet · 需要审批',
      iconAsset: trayNeedsLoginIcon,
    ),
    CoreState.failed => const TrayPresentation(
      visualState: TrayVisualState.failed,
      statusLabel: '失败',
      tooltip: 'tailnet · 失败',
      iconAsset: trayFailedIcon,
    ),
    CoreState.starting => const TrayPresentation(
      visualState: TrayVisualState.unconfigured,
      statusLabel: '启动中',
      tooltip: 'tailnet · 启动中',
      iconAsset: trayUnconfiguredIcon,
    ),
    CoreState.stopped => const TrayPresentation(
      visualState: TrayVisualState.unconfigured,
      statusLabel: '已停止',
      tooltip: 'tailnet · 已停止',
      iconAsset: trayUnconfiguredIcon,
    ),
    CoreState.unconfigured || null => const TrayPresentation(
      visualState: TrayVisualState.unconfigured,
      statusLabel: '未配置',
      tooltip: 'tailnet · 未配置',
      iconAsset: trayUnconfiguredIcon,
    ),
    CoreState.unknown => const TrayPresentation(
      visualState: TrayVisualState.unconfigured,
      statusLabel: '未知',
      tooltip: 'tailnet · 未知',
      iconAsset: trayUnconfiguredIcon,
    ),
  };
}

List<TrayMenuEntry> trayMenuFor(TrayPresentation presentation) {
  return [
    TrayMenuEntry.action(
      TrayMenuAction.status,
      '状态：${presentation.statusLabel}',
    ),
    const TrayMenuEntry.separator(),
    const TrayMenuEntry.show('显示主窗口'),
    const TrayMenuEntry.settings('打开设置'),
    const TrayMenuEntry.separator(),
    const TrayMenuEntry.quit('退出'),
  ];
}

abstract class TrayBackend {
  void addListener(TrayListener listener);

  void removeListener(TrayListener listener);

  Future<void> setIcon(String iconPath);

  Future<void> setToolTip(String toolTip);

  Future<void> setContextMenu(Menu menu);

  Future<void> popUpContextMenu();

  Future<void> destroy();
}

class SystemTrayBackend implements TrayBackend {
  @override
  void addListener(TrayListener listener) => trayManager.addListener(listener);

  @override
  void removeListener(TrayListener listener) =>
      trayManager.removeListener(listener);

  @override
  Future<void> setIcon(String iconPath) => trayManager.setIcon(iconPath);

  @override
  Future<void> setToolTip(String toolTip) => trayManager.setToolTip(toolTip);

  @override
  Future<void> setContextMenu(Menu menu) => trayManager.setContextMenu(menu);

  @override
  Future<void> popUpContextMenu() => trayManager.popUpContextMenu();

  @override
  Future<void> destroy() => trayManager.destroy();
}

abstract class TrayController {
  Future<void> applyPresentation(TrayPresentation presentation);

  Future<void> destroy();
}

class AppTrayController with TrayListener implements TrayController {
  AppTrayController._({
    required Future<void> Function() onShow,
    required Future<void> Function() onSettings,
    required Future<void> Function() onQuit,
    required TrayBackend backend,
  }) : _onShow = onShow,
       _onSettings = onSettings,
       _onQuit = onQuit,
       _backend = backend;

  final Future<void> Function() _onShow;
  final Future<void> Function() _onSettings;
  final Future<void> Function() _onQuit;
  final TrayBackend _backend;
  bool _destroyed = false;
  TrayPresentation? _presentation;
  String? _iconAsset;

  static Future<AppTrayController?> initialize({
    required Future<void> Function() onShow,
    required Future<void> Function() onSettings,
    required Future<void> Function() onQuit,
    TrayBackend? backend,
  }) async {
    final resolvedBackend = backend ?? SystemTrayBackend();
    final controller = AppTrayController._(
      onShow: onShow,
      onSettings: onSettings,
      onQuit: onQuit,
      backend: resolvedBackend,
    );
    try {
      resolvedBackend.addListener(controller);
      await controller._applyPresentation(
        trayPresentationFor(CoreState.unconfigured),
      );
      return controller;
    } catch (_) {
      resolvedBackend.removeListener(controller);
      try {
        await resolvedBackend.destroy();
      } catch (_) {}
      return null;
    }
  }

  @override
  Future<void> applyPresentation(TrayPresentation presentation) async {
    try {
      await _applyPresentation(presentation);
    } catch (_) {}
  }

  Future<void> _applyPresentation(TrayPresentation presentation) async {
    if (_destroyed || presentation == _presentation) {
      return;
    }
    final previous = _presentation;
    _presentation = presentation;
    try {
      if (_iconAsset != presentation.iconAsset) {
        await _backend.setIcon(presentation.iconAsset);
        _iconAsset = presentation.iconAsset;
      }
      await _backend.setToolTip(presentation.tooltip);
      final items = <MenuItem>[
        for (final entry in trayMenuFor(presentation))
          if (entry.separator)
            MenuItem.separator()
          else
            MenuItem(
              key: entry.action.name,
              label: entry.label,
              disabled: entry.disabled,
            ),
      ];
      await _backend.setContextMenu(Menu(items: items));
    } catch (_) {
      _presentation = previous;
      rethrow;
    }
  }

  @override
  Future<void> destroy() async {
    if (_destroyed) {
      return;
    }
    _destroyed = true;
    _backend.removeListener(this);
    try {
      await _backend.destroy();
    } catch (_) {}
  }

  @override
  void onTrayIconMouseDown() {
    unawaited(_onShow());
  }

  @override
  void onTrayIconRightMouseDown() {
    unawaited(_backend.popUpContextMenu());
  }

  @override
  void onTrayMenuItemClick(MenuItem menuItem) {
    switch (menuItem.key) {
      case 'show':
        unawaited(_onShow());
      case 'settings':
        unawaited(_onSettings());
      case 'quit':
        unawaited(_onQuit());
    }
  }
}
