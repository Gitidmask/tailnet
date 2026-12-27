import 'dart:convert';
import 'dart:io';
import 'dart:ui' show Rect;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:tailnet/src/desktop/startup_registry.dart';
import 'package:tailnet/src/desktop/window_geometry.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/preferences_controller.dart';

class _FakeRegistry implements StartupRegistry {
  String? value;
  Object? readError;
  Object? writeError;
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
    final error = writeError;
    if (error != null) {
      throw error;
    }
    writes.add((enabled: enabled, executablePath: executablePath));
    value = enabled ? buildStartupCommand(executablePath) : null;
  }
}

void main() {
  group('startup registry', () {
    test('builds quoted HKCU Run commands and query arguments', () {
      const exe = r'C:\Program Files\tailnet\tailnet.exe';
      expect(buildStartupCommand(exe), '"$exe"');
      final add = buildStartupAddArgs(exe);
      expect(add, [
        'add',
        kStartupRegistryKey,
        '/v',
        'tailnet',
        '/t',
        'REG_SZ',
        '/d',
        '"$exe"',
        '/f',
      ]);
      expect(buildStartupDeleteArgs(), [
        'delete',
        kStartupRegistryKey,
        '/v',
        'tailnet',
        '/f',
      ]);
      expect(buildStartupQueryArgs(), [
        'query',
        kStartupRegistryKey,
        '/v',
        'tailnet',
      ]);
    });

    test('parses reg query output and matches executable paths', () {
      const output = '''

HKEY_CURRENT_USER\\Software\\Microsoft\\Windows\\CurrentVersion\\Run
    Other    REG_SZ    C:\\Other\\app.exe
    tailnet    REG_SZ    "C:\\Program Files\\tailnet\\tailnet.exe"
''';
      final command = parseStartupRegistryQuery(output);
      expect(command, r'"C:\Program Files\tailnet\tailnet.exe"');
      expect(
        startupCommandMatches(command, r'C:\Program Files\tailnet\tailnet.exe'),
        isTrue,
      );
      expect(
        startupCommandMatches(
          r'"c:/program files/tailnet/tailnet.exe"',
          r'C:\Program Files\tailnet\tailnet.exe',
        ),
        isTrue,
      );
      expect(
        startupCommandMatches(command, r'D:\tailnet\tailnet.exe'),
        isFalse,
      );
      expect(parseStartupRegistryQuery('no matching value'), isNull);
      expect(startupCommandMatches(null, r'C:\tailnet.exe'), isFalse);
    });

    test('reads, writes and removes the HKCU Run value via reg.exe', () async {
      final calls = <List<String>>[];
      var exitCode = 0;
      WindowsStartupRegistry registry = WindowsStartupRegistry(
        runner: (executable, arguments) async {
          calls.add([executable, ...arguments]);
          return ProcessResult(
            0,
            exitCode,
            exitCode == 0
                ? 'HKEY_CURRENT_USER\\...\\Run\n    tailnet    REG_SZ    "C:\\tailnet\\tailnet.exe"\n'
                : '',
            exitCode == 0 ? '' : 'not found',
          );
        },
      );

      expect(await registry.read(), r'"C:\tailnet\tailnet.exe"');
      expect(calls.single.first, 'reg.exe');
      expect(calls.single.skip(1), buildStartupQueryArgs());

      await registry.setEnabled(
        true,
        executablePath: r'C:\Program Files\tailnet\tailnet.exe',
      );
      expect(
        calls.last.skip(1),
        buildStartupAddArgs(r'C:\Program Files\tailnet\tailnet.exe'),
      );
      await registry.setEnabled(
        false,
        executablePath: r'C:\Program Files\tailnet\tailnet.exe',
      );
      expect(calls.last.skip(1), buildStartupDeleteArgs());

      exitCode = 1;
      expect(await registry.read(), isNull);
      await expectLater(
        registry.setEnabled(true, executablePath: r'C:\tailnet.exe'),
        throwsA(isA<StartupRegistryException>()),
      );
    });
  });

  group('window geometry', () {
    const workArea = Rect.fromLTWH(0, 0, 1920, 1040);

    test('clamps off-screen, tiny and oversized geometry', () {
      final offScreen = clampWindowGeometry(
        const WindowGeometry(x: 5000, y: 5000, width: 1000, height: 700),
        workArea,
      );
      expect(offScreen.x, 920);
      expect(offScreen.y, 340);
      expect(offScreen.width, 1000);
      expect(offScreen.height, 700);

      final tiny = clampWindowGeometry(
        const WindowGeometry(x: 10, y: 20, width: 200, height: 100),
        workArea,
      );
      expect(tiny.width, kMinimumWindowSize.width);
      expect(tiny.height, kMinimumWindowSize.height);
      expect(tiny.x, 10);
      expect(tiny.y, 20);

      final huge = clampWindowGeometry(
        const WindowGeometry(x: -500, y: -500, width: 3000, height: 2000),
        workArea,
      );
      expect(huge.width, 1920);
      expect(huge.height, 1040);
      expect(huge.x, 0);
      expect(huge.y, 0);
    });

    test('picks the display with the largest intersection', () {
      const left = Rect.fromLTWH(0, 0, 1920, 1040);
      const right = Rect.fromLTWH(1920, 0, 1920, 1040);
      final geometry = const WindowGeometry(
        x: 1700,
        y: 100,
        width: 1000,
        height: 700,
      );
      final target = pickWorkArea(geometry, const [
        left,
        right,
      ], primaryWorkArea: left);
      expect(target, right);
      final clamped = clampGeometryToWorkAreas(geometry, const [
        left,
        right,
      ], primaryWorkArea: left);
      expect(clamped.x, 1920);
      expect(clamped.x + clamped.width, lessThanOrEqualTo(3840));
      expect(clamped.y, 100);
    });

    test('falls back to nearest display then primary when no intersection', () {
      const left = Rect.fromLTWH(0, 0, 1920, 1040);
      const right = Rect.fromLTWH(1920, 0, 1920, 1040);
      const farLeft = WindowGeometry(
        x: -5000,
        y: 100,
        width: 1000,
        height: 700,
      );
      expect(
        clampGeometryToWorkAreas(farLeft, const [
          right,
          left,
        ], primaryWorkArea: right).x,
        0,
      );
      expect(
        pickWorkArea(
          const WindowGeometry(x: 9000, y: 9000, width: 1000, height: 700),
          const [left, right],
          primaryWorkArea: left,
        ),
        right,
      );
      expect(
        pickWorkArea(
          const WindowGeometry(x: 0, y: 0, width: 1000, height: 700),
          const [],
          primaryWorkArea: left,
        ),
        left,
      );
    });
  });

  group('AppPreferences', () {
    test('round-trips JSON and ignores invalid values', () {
      const prefs = AppPreferences(
        launchAtLogin: true,
        startMinimized: true,
        autoOpenAuthUrl: false,
        windowGeometry: WindowGeometry(x: 10, y: 20, width: 1000, height: 700),
      );
      final parsed = AppPreferences.fromJson(prefs.toJson());
      expect(parsed, prefs);
      expect(parsed.toJson()['windowGeometry'], {
        'x': 10.0,
        'y': 20.0,
        'width': 1000.0,
        'height': 700.0,
      });

      final defaults = AppPreferences.fromJson({
        'launchAtLogin': 'yes',
        'startMinimized': 1,
        'autoOpenAuthUrl': 'no',
        'windowGeometry': {'x': 0, 'y': 0, 'width': -1, 'height': 10},
      });
      expect(defaults.launchAtLogin, isFalse);
      expect(defaults.startMinimized, isFalse);
      expect(defaults.autoOpenAuthUrl, isTrue);
      expect(defaults.windowGeometry, isNull);
    });

    test(
      'file store saves and loads asynchronously and tolerates corruption',
      () async {
        final dir = await Directory.systemTemp.createTemp('tailnet-prefs-');
        addTearDown(() async {
          if (await dir.exists()) {
            await dir.delete(recursive: true);
          }
        });
        final store = FilePreferencesStore(dir.path);
        expect(await store.load(), const AppPreferences());
        const prefs = AppPreferences(
          startMinimized: true,
          autoOpenAuthUrl: false,
        );
        await store.save(prefs);
        expect(await store.load(), prefs);
        expect(await store.file.exists(), isTrue);

        await store.file.writeAsString('{not json');
        expect(await store.load(), const AppPreferences());
        await store.file.writeAsString(jsonEncode(['not', 'a', 'map']));
        expect(await store.load(), const AppPreferences());
      },
    );

    test('preference notifier persists toggles and registry updates', () async {
      final store = MemoryPreferencesStore();
      final registry = _FakeRegistry();
      final container = ProviderContainer(
        overrides: [
          preferencesStoreProvider.overrideWithValue(store),
          startupRegistryProvider.overrideWithValue(registry),
          executablePathProvider.overrideWithValue(r'C:\tailnet\tailnet.exe'),
        ],
      );
      addTearDown(container.dispose);
      final notifier = container.read(preferencesProvider.notifier);

      await notifier.setLaunchAtLogin(true);
      expect(registry.writes.single, (
        enabled: true,
        executablePath: r'C:\tailnet\tailnet.exe',
      ));
      expect(container.read(preferencesProvider).launchAtLogin, isTrue);
      expect(store.value.launchAtLogin, isTrue);

      await notifier.setStartMinimized(true);
      await notifier.setAutoOpenAuthUrl(false);
      const geometry = WindowGeometry(x: 1, y: 2, width: 1000, height: 700);
      await notifier.setWindowGeometry(geometry);
      final state = container.read(preferencesProvider);
      expect(state.startMinimized, isTrue);
      expect(state.autoOpenAuthUrl, isFalse);
      expect(state.windowGeometry, geometry);
      expect(store.saveCalls, 4);
    });

    test(
      'failed registry write leaves launch-at-login state unchanged',
      () async {
        final store = MemoryPreferencesStore();
        final registry = _FakeRegistry()
          ..writeError = const StartupRegistryException('registry denied');
        final container = ProviderContainer(
          overrides: [
            preferencesStoreProvider.overrideWithValue(store),
            startupRegistryProvider.overrideWithValue(registry),
            executablePathProvider.overrideWithValue(r'C:\tailnet.exe'),
          ],
        );
        addTearDown(container.dispose);

        await expectLater(
          container.read(preferencesProvider.notifier).setLaunchAtLogin(true),
          throwsA(isA<StartupRegistryException>()),
        );
        expect(container.read(preferencesProvider).launchAtLogin, isFalse);
        expect(store.saveCalls, 0);
      },
    );
  });
}
