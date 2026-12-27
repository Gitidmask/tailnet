import 'dart:convert';
import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:path/path.dart' as p;
import 'package:tailnet/src/desktop/startup_registry.dart';
import 'package:tailnet/src/models/models.dart';

abstract class PreferencesStore {
  Future<AppPreferences> load();

  Future<void> save(AppPreferences preferences);
}

class MemoryPreferencesStore implements PreferencesStore {
  MemoryPreferencesStore([this.value = const AppPreferences()]);

  AppPreferences value;
  Object? loadError;
  Object? saveError;
  int loadCalls = 0;
  int saveCalls = 0;

  @override
  Future<AppPreferences> load() async {
    loadCalls++;
    final error = loadError;
    if (error != null) {
      throw error;
    }
    return value;
  }

  @override
  Future<void> save(AppPreferences preferences) async {
    saveCalls++;
    final error = saveError;
    if (error != null) {
      throw error;
    }
    value = preferences;
  }
}

class FilePreferencesStore implements PreferencesStore {
  FilePreferencesStore(
    String dataDir, {
    String fileName = 'ui-preferences.json',
  }) : file = File(p.join(dataDir, fileName));

  final File file;

  @override
  Future<AppPreferences> load() async {
    if (!await file.exists()) {
      return const AppPreferences();
    }
    final text = await file.readAsString();
    if (text.trim().isEmpty) {
      return const AppPreferences();
    }
    try {
      final decoded = jsonDecode(text);
      if (decoded is Map) {
        return AppPreferences.fromJson({
          for (final entry in decoded.entries)
            entry.key.toString(): entry.value,
        });
      }
    } on FormatException {
      return const AppPreferences();
    }
    return const AppPreferences();
  }

  @override
  Future<void> save(AppPreferences preferences) async {
    await file.parent.create(recursive: true);
    final temp = File('${file.path}.tmp');
    await temp.writeAsString(
      '${const JsonEncoder.withIndent('  ').convert(preferences.toJson())}\n',
      flush: true,
    );
    if (await file.exists()) {
      await file.delete();
    }
    await temp.rename(file.path);
  }
}

final initialPreferencesProvider = Provider<AppPreferences>(
  (ref) => const AppPreferences(),
);

final preferencesStoreProvider = Provider<PreferencesStore>(
  (ref) => MemoryPreferencesStore(),
);

final startupRegistryProvider = Provider<StartupRegistry>(
  (ref) => WindowsStartupRegistry(),
);

final executablePathProvider = Provider<String>(
  (ref) => Platform.resolvedExecutable,
);

final preferencesProvider =
    NotifierProvider<PreferencesNotifier, AppPreferences>(
      PreferencesNotifier.new,
    );

class PreferencesNotifier extends Notifier<AppPreferences> {
  @override
  AppPreferences build() => ref.read(initialPreferencesProvider);

  PreferencesStore get _store => ref.read(preferencesStoreProvider);

  Future<void> setLaunchAtLogin(bool value) async {
    final registry = ref.read(startupRegistryProvider);
    await registry.setEnabled(
      value,
      executablePath: ref.read(executablePathProvider),
    );
    final next = state.copyWith(launchAtLogin: value);
    try {
      await _store.save(next);
    } finally {
      state = next;
    }
  }

  Future<void> setStartMinimized(bool value) async {
    final next = state.copyWith(startMinimized: value);
    await _store.save(next);
    state = next;
  }

  Future<void> setAutoOpenAuthUrl(bool value) async {
    final next = state.copyWith(autoOpenAuthUrl: value);
    await _store.save(next);
    state = next;
  }

  Future<void> setWindowGeometry(WindowGeometry geometry) async {
    final next = state.copyWith(windowGeometry: geometry);
    state = next;
    await _store.save(next);
  }
}
