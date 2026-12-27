import 'package:flutter/widgets.dart';
import 'package:tailnet/src/desktop/tray_controller.dart';
import 'package:tailnet/src/desktop/window_controller.dart';

class DesktopScope extends InheritedWidget {
  const DesktopScope({
    super.key,
    this.window,
    this.tray,
    this.onQuit,
    required super.child,
  });

  final WindowController? window;
  final TrayController? tray;
  final Future<void> Function()? onQuit;

  static DesktopScope? maybeOf(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<DesktopScope>();

  @override
  bool updateShouldNotify(DesktopScope oldWidget) =>
      window != oldWidget.window ||
      tray != oldWidget.tray ||
      onQuit != oldWidget.onQuit;
}
