// ignore_for_file: prefer_initializing_formals

import 'dart:async';

import 'package:tray_manager/tray_manager.dart';

abstract class TrayController {
  Future<void> setToolTip(String toolTip);

  Future<void> destroy();
}

class AppTrayController with TrayListener implements TrayController {
  AppTrayController._({
    required Future<void> Function() onShow,
    required Future<void> Function() onQuit,
  }) : _onShow = onShow,
       _onQuit = onQuit;

  final Future<void> Function() _onShow;
  final Future<void> Function() _onQuit;
  bool _destroyed = false;
  String? _toolTip;

  static Future<AppTrayController?> initialize({
    required Future<void> Function() onShow,
    required Future<void> Function() onQuit,
  }) async {
    final controller = AppTrayController._(onShow: onShow, onQuit: onQuit);
    try {
      trayManager.addListener(controller);
      await trayManager.setIcon('assets/tray_icon.ico');
      await trayManager.setToolTip('tailnet');
      controller._toolTip = 'tailnet';
      await trayManager.setContextMenu(
        Menu(
          items: [
            MenuItem(key: 'show', label: '显示主窗口'),
            MenuItem.separator(),
            MenuItem(key: 'quit', label: '退出'),
          ],
        ),
      );
      return controller;
    } catch (_) {
      trayManager.removeListener(controller);
      return null;
    }
  }

  @override
  Future<void> setToolTip(String toolTip) async {
    if (_destroyed || toolTip == _toolTip) {
      return;
    }
    _toolTip = toolTip;
    try {
      await trayManager.setToolTip(toolTip);
    } catch (_) {}
  }

  @override
  Future<void> destroy() async {
    if (_destroyed) {
      return;
    }
    _destroyed = true;
    trayManager.removeListener(this);
    try {
      await trayManager.destroy();
    } catch (_) {}
  }

  @override
  void onTrayIconMouseDown() {
    unawaited(_onShow());
  }

  @override
  void onTrayIconRightMouseDown() {
    unawaited(trayManager.popUpContextMenu());
  }

  @override
  void onTrayMenuItemClick(MenuItem menuItem) {
    switch (menuItem.key) {
      case 'show':
        unawaited(_onShow());
      case 'quit':
        unawaited(_onQuit());
    }
  }
}
