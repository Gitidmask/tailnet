import 'package:flutter/foundation.dart';
import 'package:tailnet/src/models/models.dart';

enum AppPhase { starting, ready, failed }

const _unset = Object();

@immutable
class AppState {
  const AppState({
    this.phase = AppPhase.starting,
    this.startupError,
    this.startupStderrTail = '',
    this.startupLogPath,
    this.status,
    this.settings,
    this.interfaces = const [],
    this.statusError,
    this.health,
    this.healthError,
  });

  const AppState.starting() : this();

  factory AppState.failed({
    required String error,
    String stderrTail = '',
    String? logPath,
  }) {
    return AppState(
      phase: AppPhase.failed,
      startupError: error,
      startupStderrTail: stderrTail,
      startupLogPath: logPath,
    );
  }

  final AppPhase phase;
  final String? startupError;
  final String startupStderrTail;
  final String? startupLogPath;
  final CoreStatus? status;
  final SettingsResponse? settings;
  final List<InterfaceInfo> interfaces;
  final String? statusError;
  final CoreHealth? health;
  final String? healthError;

  Config? get config => status?.config ?? settings?.config;

  String get interfaceName => config?.interfaceName.trim() ?? '';

  bool get hasInterface => interfaceName.isNotEmpty;

  bool get isReady => phase == AppPhase.ready;

  bool get interfaceUnavailable {
    final current = status;
    if (current == null || !hasInterface) {
      return false;
    }
    return !current.interface.available;
  }

  AppState copyWith({
    AppPhase? phase,
    Object? startupError = _unset,
    Object? startupStderrTail = _unset,
    Object? startupLogPath = _unset,
    Object? status = _unset,
    Object? settings = _unset,
    List<InterfaceInfo>? interfaces,
    Object? statusError = _unset,
    Object? health = _unset,
    Object? healthError = _unset,
  }) {
    return AppState(
      phase: phase ?? this.phase,
      startupError: identical(startupError, _unset)
          ? this.startupError
          : startupError as String?,
      startupStderrTail: identical(startupStderrTail, _unset)
          ? this.startupStderrTail
          : startupStderrTail as String,
      startupLogPath: identical(startupLogPath, _unset)
          ? this.startupLogPath
          : startupLogPath as String?,
      status: identical(status, _unset) ? this.status : status as CoreStatus?,
      settings: identical(settings, _unset)
          ? this.settings
          : settings as SettingsResponse?,
      interfaces: interfaces ?? this.interfaces,
      statusError: identical(statusError, _unset)
          ? this.statusError
          : statusError as String?,
      health: identical(health, _unset) ? this.health : health as CoreHealth?,
      healthError: identical(healthError, _unset)
          ? this.healthError
          : healthError as String?,
    );
  }
}
