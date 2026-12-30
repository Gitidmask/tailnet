import 'package:flutter/foundation.dart';
import 'package:tailnet/src/models/config.dart';
import 'package:tailnet/src/models/json_utils.dart';
import 'package:tailnet/src/models/security.dart';

@immutable
class SettingsResponse {
  const SettingsResponse({
    this.config = const Config(),
    this.secrets = const SecretPresence(),
    this.dataDir = '',
    this.configPath = '',
  });

  factory SettingsResponse.fromJson(Map<String, Object?> json) {
    return SettingsResponse(
      config: Config.fromJson(mapValue(json['config'])),
      secrets: SecretPresence.fromJson(mapValue(json['secrets'])),
      dataDir: stringValue(json['dataDir']),
      configPath: stringValue(json['configPath']),
    );
  }

  final Config config;
  final SecretPresence secrets;
  final String dataDir;
  final String configPath;

  SettingsResponse copyWith({
    Config? config,
    SecretPresence? secrets,
    String? dataDir,
    String? configPath,
  }) {
    return SettingsResponse(
      config: config ?? this.config,
      secrets: secrets ?? this.secrets,
      dataDir: dataDir ?? this.dataDir,
      configPath: configPath ?? this.configPath,
    );
  }
}
