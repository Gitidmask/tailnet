import 'package:flutter/foundation.dart';
import 'package:tailnet/src/models/config.dart';
import 'package:tailnet/src/models/json_utils.dart';

@immutable
class SettingsResponse {
  const SettingsResponse({
    this.config = const Config(),
    this.dataDir = '',
    this.configPath = '',
  });

  factory SettingsResponse.fromJson(Map<String, Object?> json) {
    return SettingsResponse(
      config: Config.fromJson(mapValue(json['config'])),
      dataDir: stringValue(json['dataDir']),
      configPath: stringValue(json['configPath']),
    );
  }

  final Config config;
  final String dataDir;
  final String configPath;

  SettingsResponse copyWith({
    Config? config,
    String? dataDir,
    String? configPath,
  }) {
    return SettingsResponse(
      config: config ?? this.config,
      dataDir: dataDir ?? this.dataDir,
      configPath: configPath ?? this.configPath,
    );
  }
}
