import 'package:flutter/foundation.dart';
import 'package:tailnet/src/models/json_utils.dart';

@immutable
class ForwardRule {
  const ForwardRule({this.listen = '', this.target = ''});

  factory ForwardRule.fromJson(Map<String, Object?> json) {
    return ForwardRule(
      listen: stringValue(json['listen']),
      target: stringValue(json['target']),
    );
  }

  final String listen;
  final String target;

  Map<String, Object?> toJson() => {'listen': listen, 'target': target};

  ForwardRule copyWith({String? listen, String? target}) {
    return ForwardRule(
      listen: listen ?? this.listen,
      target: target ?? this.target,
    );
  }

  @override
  bool operator ==(Object other) {
    return identical(this, other) ||
        other is ForwardRule &&
            other.listen == listen &&
            other.target == target;
  }

  @override
  int get hashCode => Object.hash(listen, target);
}

@immutable
class ProxyAuthConfig {
  const ProxyAuthConfig({
    this.username = '',
    this.password = '',
    this.passwordFile = '',
  });

  factory ProxyAuthConfig.fromJson(Map<String, Object?> json) {
    return ProxyAuthConfig(
      username: stringValue(json['username']),
      password: stringValue(json['password']),
      passwordFile: stringValue(json['passwordFile']),
    );
  }

  final String username;
  final String password;
  final String passwordFile;

  bool get enabled =>
      username.isNotEmpty || password.isNotEmpty || passwordFile.isNotEmpty;

  Map<String, Object?> toJson() => {
    'username': username,
    'password': password,
    'passwordFile': passwordFile,
  };

  ProxyAuthConfig copyWith({
    String? username,
    String? password,
    String? passwordFile,
  }) {
    return ProxyAuthConfig(
      username: username ?? this.username,
      password: password ?? this.password,
      passwordFile: passwordFile ?? this.passwordFile,
    );
  }

  @override
  bool operator ==(Object other) {
    return identical(this, other) ||
        other is ProxyAuthConfig &&
            other.username == username &&
            other.password == password &&
            other.passwordFile == passwordFile;
  }

  @override
  int get hashCode => Object.hash(username, password, passwordFile);
}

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
    this.forwards = const [],
    this.proxyAuth = const ProxyAuthConfig(),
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
      forwards: [
        for (final item in mapListValue(json['forwards']))
          ForwardRule.fromJson(item),
      ],
      proxyAuth: ProxyAuthConfig.fromJson(mapValue(json['proxyAuth'])),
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
  final List<ForwardRule> forwards;
  final ProxyAuthConfig proxyAuth;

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
    'forwards': [for (final rule in forwards) rule.toJson()],
    'proxyAuth': proxyAuth.toJson(),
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
    List<ForwardRule>? forwards,
    ProxyAuthConfig? proxyAuth,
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
      forwards: forwards ?? this.forwards,
      proxyAuth: proxyAuth ?? this.proxyAuth,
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
            other.allowPublic == allowPublic &&
            listEquals(other.forwards, forwards) &&
            other.proxyAuth == proxyAuth;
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
    Object.hashAll(forwards),
    proxyAuth,
  );
}
