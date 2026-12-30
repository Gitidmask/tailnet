import 'package:flutter/foundation.dart';
import 'package:tailnet/src/models/json_utils.dart';

@immutable
class SecretPresence {
  const SecretPresence({
    this.authKeySet = false,
    this.proxyPasswordSet = false,
  });

  factory SecretPresence.fromJson(Map<String, Object?> json) {
    return SecretPresence(
      authKeySet: boolValue(json['authKeySet']),
      proxyPasswordSet: boolValue(json['proxyPasswordSet']),
    );
  }

  final bool authKeySet;
  final bool proxyPasswordSet;

  @override
  bool operator ==(Object other) {
    return identical(this, other) ||
        other is SecretPresence &&
            other.authKeySet == authKeySet &&
            other.proxyPasswordSet == proxyPasswordSet;
  }

  @override
  int get hashCode => Object.hash(authKeySet, proxyPasswordSet);
}

@immutable
class SecurityStatus {
  const SecurityStatus({this.passwordConfigured = false});

  factory SecurityStatus.fromJson(Map<String, Object?> json) {
    return SecurityStatus(
      passwordConfigured: boolValue(json['passwordConfigured']),
    );
  }

  final bool passwordConfigured;
}
