import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:tailnet/src/app.dart';
import 'package:tailnet/src/desktop/startup_registry.dart';
import 'package:tailnet/src/desktop/tray_controller.dart';
import 'package:tailnet/src/desktop/window_controller.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/preferences_controller.dart';
import 'package:tailnet/src/state/providers.dart';

import 'fake_tailnet_api.dart';

class FakeStartupRegistry implements StartupRegistry {
  String? value;
  Object? readError;
  Object? writeError;
  Completer<void>? writeGate;
  final List<({bool enabled, String executablePath})> writes = [];

  @override
  Future<String?> read() async {
    final error = readError;
    if (error != null) {
      throw error;
    }
    return value;
  }

  @override
  Future<void> setEnabled(
    bool enabled, {
    required String executablePath,
  }) async {
    final gate = writeGate;
    if (gate != null) {
      await gate.future;
    }
    final error = writeError;
    if (error != null) {
      throw error;
    }
    writes.add((enabled: enabled, executablePath: executablePath));
    value = enabled ? buildStartupCommand(executablePath) : null;
  }
}

class TestHarness {
  TestHarness({
    required this.api,
    required this.copied,
    required this.opened,
    required this.openedDirs,
    required this.preferencesStore,
    required this.startupRegistry,
    this.window,
    this.tray,
  });

  final FakeTailnetApi api;
  final List<String> copied;
  final List<String> opened;
  final List<String> openedDirs;
  final MemoryPreferencesStore preferencesStore;
  final FakeStartupRegistry startupRegistry;
  final FakeWindowController? window;
  final FakeTrayController? tray;
}

class FakeWindowController implements WindowController {
  final ValueNotifier<bool> maximized = ValueNotifier<bool>(false);
  final ValueNotifier<bool> visible = ValueNotifier<bool>(true);
  final List<String> calls = [];

  @override
  ValueListenable<bool> get isMaximized => maximized;

  @override
  ValueListenable<bool> get isVisible => visible;

  @override
  Future<void> show() async => calls.add('show');

  @override
  Future<void> hideToTray() async => calls.add('hideToTray');

  @override
  Future<void> minimize() async => calls.add('minimize');

  @override
  Future<void> toggleMaximize() async {
    calls.add('toggleMaximize');
    maximized.value = !maximized.value;
  }

  @override
  Future<void> startDragging() async => calls.add('startDragging');

  @override
  Future<void> closeToTray() async => calls.add('closeToTray');

  @override
  Future<void> destroy() async => calls.add('destroy');

  @override
  Future<void> dispose() async => calls.add('dispose');
}

class FakeTrayController implements TrayController {
  final List<TrayPresentation> presentations = [];
  final List<String> tooltips = [];
  bool destroyed = false;

  @override
  Future<void> applyPresentation(TrayPresentation presentation) async {
    presentations.add(presentation);
    tooltips.add(presentation.tooltip);
  }

  @override
  Future<void> destroy() async => destroyed = true;
}

Future<TestHarness> pumpTailnetApp(
  WidgetTester tester, {
  FakeTailnetApi? api,
  Object? starterError,
  Future<SidecarSession> Function()? starter,
  FakeWindowController? window,
  FakeTrayController? tray,
  Size size = const Size(1240, 900),
  bool settle = true,
  AppPreferences initialPreferences = const AppPreferences(),
  MemoryPreferencesStore? preferencesStore,
  FakeStartupRegistry? startupRegistry,
  Future<void> Function(String path)? directoryOpener,
  Duration? pollInterval,
}) async {
  final fakeApi = api ?? FakeTailnetApi();
  final store = preferencesStore ?? MemoryPreferencesStore(initialPreferences);
  final registry = startupRegistry ?? FakeStartupRegistry();
  final harness = TestHarness(
    api: fakeApi,
    copied: [],
    opened: [],
    openedDirs: [],
    preferencesStore: store,
    startupRegistry: registry,
    window: window,
    tray: tray,
  );
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1.0;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);

  await tester.pumpWidget(
    ProviderScope(
      overrides: [
        sidecarStarterProvider.overrideWithValue(() async {
          final custom = starter;
          if (custom != null) {
            return custom();
          }
          final error = starterError;
          if (error != null) {
            throw error;
          }
          return SidecarSession(
            api: fakeApi,
            stop: () async {
              fakeApi.close();
            },
          );
        }),
        pollIntervalProvider.overrideWithValue(pollInterval),
        clipboardWriterProvider.overrideWithValue((text) async {
          harness.copied.add(text);
        }),
        urlOpenerProvider.overrideWithValue((uri) async {
          harness.opened.add(uri.toString());
          return true;
        }),
        directoryOpenerProvider.overrideWithValue(
          directoryOpener ??
              (path) async {
                harness.openedDirs.add(path);
              },
        ),
        preferencesStoreProvider.overrideWithValue(store),
        initialPreferencesProvider.overrideWithValue(initialPreferences),
        startupRegistryProvider.overrideWithValue(registry),
        executablePathProvider.overrideWithValue(
          r'C:\Program Files\tailnet\tailnet.exe',
        ),
      ],
      child: TailnetApp(window: window, tray: tray),
    ),
  );
  await tester.pump();
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 20));
  if (settle) {
    await tester.pumpAndSettle();
  }
  return harness;
}
