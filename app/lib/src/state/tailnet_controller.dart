import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:tailnet/src/core/api.dart';
import 'package:tailnet/src/core/sidecar.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/app_state.dart';
import 'package:tailnet/src/state/providers.dart';

final tailnetControllerProvider = NotifierProvider<TailnetController, AppState>(
  TailnetController.new,
);

class TailnetController extends Notifier<AppState> {
  SidecarSession? _session;
  Timer? _pollTimer;
  bool _polling = false;
  bool _disposed = false;
  int _generation = 0;
  Future<void>? _shutdownFuture;

  @override
  AppState build() {
    ref.onDispose(() {
      _disposed = true;
      _generation++;
      _cancelPolling();
      final session = _session;
      _session = null;
      if (session != null) {
        unawaited(session.stop());
      }
    });
    unawaited(Future<void>.microtask(_bootstrap));
    return const AppState.starting();
  }

  TailnetApi? get _api => _session?.api;

  String _messageOf(Object error) {
    if (error is ApiException) {
      return error.message;
    }
    if (error is SidecarStartException) {
      return error.message;
    }
    if (error is TimeoutException) {
      return '请求超时';
    }
    return '$error';
  }

  Future<void> _bootstrap() async {
    if (_disposed) {
      return;
    }
    final generation = ++_generation;
    final starter = ref.read(sidecarStarterProvider);
    _cancelPolling();
    final previous = _session;
    _session = null;
    if (previous != null) {
      try {
        await previous.stop();
      } catch (_) {}
    }
    if (_disposed || generation != _generation) {
      return;
    }
    state = const AppState.starting();

    final SidecarSession session;
    try {
      session = await starter();
    } on SidecarStartException catch (error) {
      if (_disposed || generation != _generation) {
        return;
      }
      state = AppState.failed(
        error: error.message,
        stderrTail: error.stderrTail,
        logPath: error.logPath,
      );
      return;
    } catch (error) {
      if (_disposed || generation != _generation) {
        return;
      }
      state = AppState.failed(error: '启动 tailnet-core 失败：$error');
      return;
    }
    if (_disposed || generation != _generation) {
      unawaited(session.stop());
      return;
    }
    _session = session;

    await _loadInitial(generation);
    if (_disposed || generation != _generation) {
      return;
    }
    _startPolling(generation);
  }

  Future<void> _loadInitial(int generation) async {
    final session = _session;
    if (session == null) {
      return;
    }
    CoreStatus? status;
    SettingsResponse? settings;
    List<InterfaceInfo>? interfaces;
    String? statusError;
    String? settingsError;
    await Future.wait([
      () async {
        try {
          status = await session.api.fetchStatus();
        } catch (error) {
          statusError = _messageOf(error);
        }
      }(),
      () async {
        try {
          settings = await session.api.fetchSettings();
        } catch (error) {
          settingsError = _messageOf(error);
        }
      }(),
      () async {
        try {
          interfaces = await session.api.fetchInterfaces();
        } catch (_) {}
      }(),
    ]);
    if (_disposed || generation != _generation) {
      return;
    }
    state = state.copyWith(
      phase: AppPhase.ready,
      status: status ?? state.status,
      settings: settings ?? state.settings,
      interfaces: interfaces ?? state.interfaces,
      statusError: statusError ?? settingsError,
    );
  }

  void _startPolling(int generation) {
    if (_disposed || generation != _generation) {
      return;
    }
    final interval = ref.read(pollIntervalProvider);
    if (interval == null || interval <= Duration.zero) {
      return;
    }
    _pollTimer?.cancel();
    _pollTimer = Timer.periodic(interval, (_) {
      unawaited(_poll(generation));
    });
  }

  void _cancelPolling() {
    _pollTimer?.cancel();
    _pollTimer = null;
  }

  Future<void> _poll(int generation) async {
    if (_polling || _disposed || generation != _generation) {
      return;
    }
    final api = _api;
    if (api == null || state.phase != AppPhase.ready) {
      return;
    }
    _polling = true;
    try {
      final status = await api.fetchStatus();
      if (_disposed || generation != _generation) {
        return;
      }
      state = state.copyWith(
        status: status,
        settings: state.settings?.copyWith(config: status.config),
        statusError: null,
      );
    } catch (error) {
      if (_disposed || generation != _generation) {
        return;
      }
      state = state.copyWith(statusError: _messageOf(error));
    } finally {
      _polling = false;
    }
  }

  Future<void> refreshStatus() async {
    final api = _api;
    if (api == null) {
      return;
    }
    final generation = _generation;
    try {
      final status = await api.fetchStatus();
      if (_disposed || generation != _generation) {
        return;
      }
      state = state.copyWith(
        status: status,
        settings: state.settings?.copyWith(config: status.config),
        statusError: null,
      );
    } catch (error) {
      if (_disposed || generation != _generation) {
        return;
      }
      state = state.copyWith(statusError: _messageOf(error));
      rethrow;
    }
  }

  Future<void> refreshSettings() async {
    final api = _api;
    if (api == null) {
      return;
    }
    final generation = _generation;
    final settings = await api.fetchSettings();
    if (_disposed || generation != _generation) {
      return;
    }
    state = state.copyWith(settings: settings);
  }

  Future<void> refreshInterfaces() async {
    final api = _api;
    if (api == null) {
      return;
    }
    final generation = _generation;
    final interfaces = await api.fetchInterfaces();
    if (_disposed || generation != _generation) {
      return;
    }
    state = state.copyWith(interfaces: interfaces);
  }

  Future<void> retryStartup() => _bootstrap();

  Future<void> login() async {
    await (_api ?? (throw const ApiException('后台服务尚未就绪'))).login();
    await refreshStatus();
  }

  Future<void> logout() async {
    await (_api ?? (throw const ApiException('后台服务尚未就绪'))).logout();
    await refreshStatus();
  }

  Future<void> setExitNode(String exitNode) async {
    final api = _api;
    if (api == null) {
      throw const ApiException('后台服务尚未就绪');
    }
    final generation = _generation;
    final status = await api.setExitNode(exitNode);
    if (_disposed || generation != _generation) {
      return;
    }
    state = state.copyWith(
      status: status,
      settings: state.settings?.copyWith(config: status.config),
    );
  }

  Future<void> saveSettings(Map<String, Object?> patch) async {
    final api = _api;
    if (api == null) {
      throw const ApiException('后台服务尚未就绪');
    }
    final generation = _generation;
    final status = await api.updateSettings(patch);
    if (_disposed || generation != _generation) {
      return;
    }
    state = state.copyWith(
      status: status,
      settings: state.settings?.copyWith(config: status.config),
      statusError: null,
    );
    try {
      await refreshSettings();
    } catch (_) {}
    try {
      await refreshStatus();
    } catch (_) {}
  }

  Future<PingResult> ping(String address) async {
    final api = _api;
    if (api == null) {
      throw const ApiException('后台服务尚未就绪');
    }
    return api.ping(address);
  }

  Future<void> shutdown() {
    return _shutdownFuture ??= _doShutdown();
  }

  Future<void> _doShutdown() async {
    _generation++;
    _cancelPolling();
    final session = _session;
    _session = null;
    if (session != null) {
      try {
        await session.stop();
      } catch (_) {}
    }
  }
}
