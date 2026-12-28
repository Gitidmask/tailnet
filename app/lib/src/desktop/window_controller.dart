import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:screen_retriever/screen_retriever.dart';
import 'package:tailnet/src/desktop/window_geometry.dart';
import 'package:tailnet/src/models/preferences.dart';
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
  AppWindowController._(
    this._onGeometryChanged,
    this._closeToTray,
    this._onClose,
  );

  final ValueNotifier<bool> _maximized = ValueNotifier<bool>(false);
  final ValueNotifier<bool> _visible = ValueNotifier<bool>(false);
  final Future<void> Function(WindowGeometry)? _onGeometryChanged;
  final bool _closeToTray;
  final Future<void> Function()? _onClose;
  Timer? _geometryTimer;
  bool _savingGeometry = false;
  bool _showRequested = false;
  bool _destroyed = false;
  bool _disposed = false;

  static Future<Rect?> _primaryWorkArea() async {
    try {
      final display = await screenRetriever.getPrimaryDisplay();
      return _workAreaOf(display);
    } catch (_) {
      return null;
    }
  }

  static Future<List<Rect>> _allWorkAreas() async {
    try {
      final displays = await screenRetriever.getAllDisplays();
      return [for (final display in displays) _workAreaOf(display)];
    } catch (_) {
      return const [];
    }
  }

  static Rect _workAreaOf(Display display) {
    final position = display.visiblePosition ?? Offset.zero;
    final size = display.visibleSize ?? display.size;
    return Rect.fromLTWH(position.dx, position.dy, size.width, size.height);
  }

  static Future<WindowGeometry?> _resolveGeometry(WindowGeometry? saved) async {
    if (saved == null || !saved.isValid) {
      return null;
    }
    final areas = await _allWorkAreas();
    final primary = await _primaryWorkArea();
    if (primary != null) {
      return clampGeometryToWorkAreas(saved, areas, primaryWorkArea: primary);
    }
    if (areas.isNotEmpty) {
      return clampGeometryToWorkAreas(
        saved,
        areas,
        primaryWorkArea: areas.first,
      );
    }
    return saved;
  }

  static Future<AppWindowController> initialize({
    WindowGeometry? savedGeometry,
    bool startMinimized = false,
    Future<void> Function(WindowGeometry)? onGeometryChanged,
    bool closeToTray = true,
    Future<void> Function()? onClose,
  }) async {
    await wm.windowManager.ensureInitialized();
    final controller = AppWindowController._(
      onGeometryChanged,
      closeToTray,
      onClose,
    );
    wm.windowManager.addListener(controller);
    await wm.windowManager.setPreventClose(closeToTray || onClose != null);
    final resolved = await _resolveGeometry(savedGeometry);
    await wm.windowManager.waitUntilReadyToShow(
      wm.WindowOptions(
        size: resolved == null
            ? kDefaultWindowSize
            : Size(resolved.width, resolved.height),
        minimumSize: kMinimumWindowSize,
        center: resolved == null,
        skipTaskbar: startMinimized ? true : null,
        title: 'tailnet',
        titleBarStyle: wm.TitleBarStyle.hidden,
        windowButtonVisibility: false,
        backgroundColor: const Color(0x00000000),
      ),
      () {
        controller._onReady(resolved, startMinimized);
      },
    );
    controller._maximized.value = await wm.windowManager.isMaximized();
    return controller;
  }

  void _onReady(WindowGeometry? geometry, bool startMinimized) {
    if (_destroyed) {
      return;
    }
    WidgetsBinding.instance.addPostFrameCallback((_) {
      unawaited(_applyInitialVisibility(geometry, startMinimized));
    });
  }

  Future<void> _applyInitialVisibility(
    WindowGeometry? geometry,
    bool startMinimized,
  ) async {
    if (_destroyed) {
      return;
    }
    if (geometry != null) {
      try {
        await wm.windowManager.setBounds(geometry.rect);
      } catch (_) {}
    }
    if (_destroyed) {
      return;
    }
    if (startMinimized && !_showRequested) {
      _visible.value = false;
      try {
        await wm.windowManager.setSkipTaskbar(true);
        await wm.windowManager.hide();
      } catch (_) {}
      return;
    }
    try {
      await _showInternal();
    } catch (_) {}
  }

  Future<void> _showInternal() async {
    if (_destroyed) {
      return;
    }
    _showRequested = true;
    await wm.windowManager.setSkipTaskbar(false);
    await wm.windowManager.show();
    await wm.windowManager.focus();
    _visible.value = true;
  }

  void _scheduleGeometrySave() {
    if (_destroyed || _onGeometryChanged == null) {
      return;
    }
    _geometryTimer?.cancel();
    _geometryTimer = Timer(const Duration(milliseconds: 350), () {
      unawaited(_saveGeometry());
    });
  }

  Future<void> _saveGeometry() async {
    final callback = _onGeometryChanged;
    if (_destroyed || callback == null || _savingGeometry) {
      return;
    }
    _savingGeometry = true;
    try {
      if (await wm.windowManager.isMaximized() ||
          await wm.windowManager.isMinimized()) {
        return;
      }
      final bounds = await wm.windowManager.getBounds();
      if (!bounds.width.isFinite ||
          !bounds.height.isFinite ||
          bounds.width <= 0 ||
          bounds.height <= 0) {
        return;
      }
      await callback(WindowGeometry.fromRect(bounds));
    } catch (_) {
    } finally {
      _savingGeometry = false;
    }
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
    _geometryTimer?.cancel();
    await _saveGeometry();
    _destroyed = true;
    wm.windowManager.removeListener(this);
    try {
      await wm.windowManager.setPreventClose(false);
      await wm.windowManager.destroy();
    } catch (_) {}
  }

  @override
  Future<void> dispose() async {
    if (_disposed) {
      return;
    }
    _disposed = true;
    _geometryTimer?.cancel();
    wm.windowManager.removeListener(this);
    _maximized.dispose();
    _visible.dispose();
  }

  @override
  void onWindowClose() {
    if (_closeToTray) {
      unawaited(hideToTray());
      return;
    }
    final onClose = _onClose;
    if (onClose != null) {
      unawaited(onClose());
    }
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

  @override
  void onWindowMoved() {
    _scheduleGeometrySave();
  }

  @override
  void onWindowResized() {
    _scheduleGeometrySave();
  }
}
