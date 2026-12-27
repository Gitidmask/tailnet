import 'package:flutter/foundation.dart';
import 'package:tailnet/src/models/json_utils.dart';

@immutable
class Config {
  const Config({
    this.interfaceName = '',
    this.listenAddr = defaultListenAddr,
    this.hostname = '',
    this.authKey = '',
    this.controlUrl = '',
    this.stateDir = '',
    this.acceptRoutes = false,
    this.exitNode = '',
    this.exitNodeAllowLanAccess = true,
    this.ephemeral = false,
    this.allowPublic = false,
  });

  factory Config.fromJson(Map<String, Object?> json) {
    return Config(
      interfaceName: stringValue(json['interfaceName']),
      listenAddr: stringValue(json['listenAddr'], defaultListenAddr),
      hostname: stringValue(json['hostname']),
      authKey: stringValue(json['authKey']),
      controlUrl: stringValue(json['controlUrl']),
      stateDir: stringValue(json['stateDir']),
      acceptRoutes: boolValue(json['acceptRoutes']),
      exitNode: stringValue(json['exitNode']),
      exitNodeAllowLanAccess: boolValue(json['exitNodeAllowLanAccess'], true),
      ephemeral: boolValue(json['ephemeral']),
      allowPublic: boolValue(json['allowPublic']),
    );
  }

  static const defaultListenAddr = '127.0.0.1:7891';

  final String interfaceName;
  final String listenAddr;
  final String hostname;
  final String authKey;
  final String controlUrl;
  final String stateDir;
  final bool acceptRoutes;
  final String exitNode;
  final bool exitNodeAllowLanAccess;
  final bool ephemeral;
  final bool allowPublic;

  Map<String, Object?> toJson() => {
    'interfaceName': interfaceName,
    'listenAddr': listenAddr,
    'hostname': hostname,
    'authKey': authKey,
    'controlUrl': controlUrl,
    'stateDir': stateDir,
    'acceptRoutes': acceptRoutes,
    'exitNode': exitNode,
    'exitNodeAllowLanAccess': exitNodeAllowLanAccess,
    'ephemeral': ephemeral,
    'allowPublic': allowPublic,
  };

  Config copyWith({
    String? interfaceName,
    String? listenAddr,
    String? hostname,
    String? authKey,
    String? controlUrl,
    String? stateDir,
    bool? acceptRoutes,
    String? exitNode,
    bool? exitNodeAllowLanAccess,
    bool? ephemeral,
    bool? allowPublic,
  }) {
    return Config(
      interfaceName: interfaceName ?? this.interfaceName,
      listenAddr: listenAddr ?? this.listenAddr,
      hostname: hostname ?? this.hostname,
      authKey: authKey ?? this.authKey,
      controlUrl: controlUrl ?? this.controlUrl,
      stateDir: stateDir ?? this.stateDir,
      acceptRoutes: acceptRoutes ?? this.acceptRoutes,
      exitNode: exitNode ?? this.exitNode,
      exitNodeAllowLanAccess:
          exitNodeAllowLanAccess ?? this.exitNodeAllowLanAccess,
      ephemeral: ephemeral ?? this.ephemeral,
      allowPublic: allowPublic ?? this.allowPublic,
    );
  }

  @override
  bool operator ==(Object other) {
    return identical(this, other) ||
        other is Config &&
            other.interfaceName == interfaceName &&
            other.listenAddr == listenAddr &&
            other.hostname == hostname &&
            other.authKey == authKey &&
            other.controlUrl == controlUrl &&
            other.stateDir == stateDir &&
            other.acceptRoutes == acceptRoutes &&
            other.exitNode == exitNode &&
            other.exitNodeAllowLanAccess == exitNodeAllowLanAccess &&
            other.ephemeral == ephemeral &&
            other.allowPublic == allowPublic;
  }

  @override
  int get hashCode => Object.hash(
    interfaceName,
    listenAddr,
    hostname,
    authKey,
    controlUrl,
    stateDir,
    acceptRoutes,
    exitNode,
    exitNodeAllowLanAccess,
    ephemeral,
    allowPublic,
  );
}
