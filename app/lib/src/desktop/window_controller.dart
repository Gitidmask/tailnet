import 'dart:async';
import 'dart:ui' show Color, Size;

import 'package:flutter/foundation.dart';
import 'package:window_manager/window_manager.dart' as wm;

abstract class WindowController {
  ValueListenable<bool> get isMaximized;

  ValueListenable<bool> get isVisible;

  Future<void> show();

  Future<void> hideToTray();

  Future<void> minimize();

  Future<void> toggleMaximize();

  Future<void> startDragging();

  Future<void> closeToTray();

  Future<void> destroy();

  Future<void> dispose();
}

class AppWindowController with wm.WindowListener implements WindowController {
  AppWindowController._();

  final ValueNotifier<bool> _maximized = ValueNotifier<bool>(false);
  final ValueNotifier<bool> _visible = ValueNotifier<bool>(false);
  bool _destroyed = false;
  bool _disposed = false;

  static Future<AppWindowController> initialize() async {
    await wm.windowManager.ensureInitialized();
    final controller = AppWindowController._();
    wm.windowManager.addListener(controller);
    await wm.windowManager.setPreventClose(true);
    await wm.windowManager.waitUntilReadyToShow(
      const wm.WindowOptions(
        size: Size(1040, 720),
        minimumSize: Size(920, 640),
        center: true,
        title: 'tailnet',
        titleBarStyle: wm.TitleBarStyle.hidden,
        windowButtonVisibility: false,
        backgroundColor: Color(0x00000000),
      ),
      () {
        unawaited(controller._showInternal());
      },
    );
    controller._maximized.value = await wm.windowManager.isMaximized();
    return controller;
  }

  Future<void> _showInternal() async {
    if (_destroyed) {
      return;
    }
    await wm.windowManager.show();
    await wm.windowManager.focus();
    _visible.value = true;
  }

  @override
  ValueListenable<bool> get isMaximized => _maximized;

  @override
  ValueListenable<bool> get isVisible => _visible;

  @override
  Future<void> show() => _showInternal();

  @override
  Future<void> hideToTray() async {
    if (_destroyed) {
      return;
    }
    await wm.windowManager.hide();
    _visible.value = false;
  }

  @override
  Future<void> minimize() => wm.windowManager.minimize();

  @override
  Future<void> toggleMaximize() async {
    if (await wm.windowManager.isMaximized()) {
      await wm.windowManager.unmaximize();
    } else {
      await wm.windowManager.maximize();
    }
  }

  @override
  Future<void> startDragging() => wm.windowManager.startDragging();

  @override
  Future<void> closeToTray() => hideToTray();

  @override
  Future<void> destroy() async {
    if (_destroyed) {
      return;
    }
    _destroyed = true;
    wm.windowManager.removeListener(this);
    await wm.windowManager.setPreventClose(false);
    await wm.windowManager.destroy();
  }

  @override
  Future<void> dispose() async {
    if (_disposed) {
      return;
    }
    _disposed = true;
    wm.windowManager.removeListener(this);
    _maximized.dispose();
    _visible.dispose();
  }

  @override
  void onWindowClose() {
    unawaited(hideToTray());
  }

  @override
  void onWindowMaximize() {
    _maximized.value = true;
  }

  @override
  void onWindowUnmaximize() {
    _maximized.value = false;
  }

  @override
  void onWindowRestore() {
    _visible.value = true;
  }
}
