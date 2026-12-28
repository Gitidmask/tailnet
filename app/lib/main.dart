import 'dart:io';

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:tailnet/src/app.dart';
import 'package:tailnet/src/core/sidecar.dart';
import 'package:tailnet/src/desktop/startup_registry.dart';
import 'package:tailnet/src/desktop/tray_controller.dart';
import 'package:tailnet/src/desktop/window_activation.dart';
import 'package:tailnet/src/desktop/window_controller.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/preferences_controller.dart';
import 'package:tailnet/src/state/providers.dart';
import 'package:tailnet/src/state/tailnet_controller.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  var dataDir = '';
  try {
    dataDir = await resolveDataDir();
  } catch (_) {}
  final store = dataDir.isEmpty
      ? MemoryPreferencesStore()
      : FilePreferencesStore(dataDir);
  AppPreferences preferences;
  try {
    preferences = await store.load();
  } catch (_) {
    preferences = const AppPreferences();
  }
  final startupRegistry = WindowsStartupRegistry();
  final executablePath = Platform.resolvedExecutable;
  try {
    final command = await startupRegistry.read();
    preferences = preferences.copyWith(
      launchAtLogin: startupCommandMatches(command, executablePath),
    );
  } catch (_) {}

  final container = ProviderContainer(
    overrides: [
      preferencesStoreProvider.overrideWithValue(store),
      initialPreferencesProvider.overrideWithValue(preferences),
      startupRegistryProvider.overrideWithValue(startupRegistry),
      executablePathProvider.overrideWithValue(executablePath),
    ],
  );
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
    tray = await AppTrayController.initialize(
      onShow: () async {
        await window?.show();
      },
      onSettings: () async {
        container.read(navigationProvider.notifier).select(AppSection.settings);
        await window?.show();
      },
      onQuit: quit,
    );
  } catch (_) {
    tray = null;
  }
  try {
    window = await AppWindowController.initialize(
      savedGeometry: preferences.windowGeometry,
      startMinimized: preferences.startMinimized && tray != null,
      closeToTray: tray != null,
      onClose: tray == null ? quit : null,
      onGeometryChanged: (geometry) async {
        try {
          await container
              .read(preferencesProvider.notifier)
              .setWindowGeometry(geometry);
        } catch (_) {}
      },
    );
  } catch (_) {
    window = null;
  }
  bindWindowActivationChannel(
    onShow: () async {
      await window?.show();
    },
  );

  runApp(
    UncontrolledProviderScope(
      container: container,
      child: TailnetApp(window: window, tray: tray, onQuit: quit),
    ),
  );
}
