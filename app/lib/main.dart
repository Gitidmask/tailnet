import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:tailnet/src/app.dart';
import 'package:tailnet/src/desktop/tray_controller.dart';
import 'package:tailnet/src/desktop/window_controller.dart';
import 'package:tailnet/src/state/tailnet_controller.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  final container = ProviderContainer();
  AppWindowController? window;
  AppTrayController? tray;
  var quitting = false;

  Future<void> quit() async {
    if (quitting) {
      return;
    }
    quitting = true;
    try {
      await container.read(tailnetControllerProvider.notifier).shutdown();
    } catch (_) {}
    await tray?.destroy();
    await window?.destroy();
  }

  try {
    window = await AppWindowController.initialize();
  } catch (_) {
    window = null;
  }
  try {
    tray = await AppTrayController.initialize(
      onShow: () async {
        await window?.show();
      },
      onQuit: quit,
    );
  } catch (_) {
    tray = null;
  }

  runApp(
    UncontrolledProviderScope(
      container: container,
      child: TailnetApp(window: window, tray: tray, onQuit: quit),
    ),
  );
}
