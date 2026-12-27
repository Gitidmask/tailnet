import 'package:flutter/foundation.dart';
import 'package:tailnet/src/models/json_utils.dart';

@immutable
class InterfaceInfo {
  const InterfaceInfo({
    this.name = '',
    this.index = 0,
    this.addresses = const [],
    this.up = false,
    this.loopback = false,
    this.isDefault = false,
  });

  factory InterfaceInfo.fromJson(Map<String, Object?> json) {
    return InterfaceInfo(
      name: stringValue(json['name']),
      index: intValue(json['index']),
      addresses: stringListValue(json['addresses']),
      up: boolValue(json['up']),
      loopback: boolValue(json['loopback']),
      isDefault: boolValue(json['default']),
    );
  }

  final String name;
  final int index;
  final List<String> addresses;
  final bool up;
  final bool loopback;
  final bool isDefault;

  bool get selectable => up && !loopback;

  String get summary {
    if (addresses.isEmpty) {
      return name;
    }
    return '$name · ${addresses.join(', ')}';
  }
}
