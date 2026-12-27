import 'dart:ui' show Rect;

import 'package:flutter/foundation.dart';
import 'package:tailnet/src/models/json_utils.dart';

const _unset = Object();

@immutable
class WindowGeometry {
  const WindowGeometry({
    required this.x,
    required this.y,
    required this.width,
    required this.height,
  });

  factory WindowGeometry.fromRect(Rect rect) {
    return WindowGeometry(
      x: rect.left,
      y: rect.top,
      width: rect.width,
      height: rect.height,
    );
  }

  static WindowGeometry? tryFromJson(Object? value) {
    final json = mapValue(value);
    final x = json['x'];
    final y = json['y'];
    final width = json['width'];
    final height = json['height'];
    if (x is! num || y is! num || width is! num || height is! num) {
      return null;
    }
    if (!x.isFinite || !y.isFinite || !width.isFinite || !height.isFinite) {
      return null;
    }
    final geometry = WindowGeometry(
      x: x.toDouble(),
      y: y.toDouble(),
      width: width.toDouble(),
      height: height.toDouble(),
    );
    return geometry.isValid ? geometry : null;
  }

  final double x;
  final double y;
  final double width;
  final double height;

  bool get isValid => width > 0 && height > 0;

  Rect get rect => Rect.fromLTWH(x, y, width, height);

  Map<String, Object?> toJson() => {
    'x': x,
    'y': y,
    'width': width,
    'height': height,
  };

  WindowGeometry copyWith({
    double? x,
    double? y,
    double? width,
    double? height,
  }) {
    return WindowGeometry(
      x: x ?? this.x,
      y: y ?? this.y,
      width: width ?? this.width,
      height: height ?? this.height,
    );
  }

  @override
  bool operator ==(Object other) {
    return identical(this, other) ||
        other is WindowGeometry &&
            other.x == x &&
            other.y == y &&
            other.width == width &&
            other.height == height;
  }

  @override
  int get hashCode => Object.hash(x, y, width, height);
}

@immutable
class AppPreferences {
  const AppPreferences({
    this.launchAtLogin = false,
    this.startMinimized = false,
    this.autoOpenAuthUrl = true,
    this.windowGeometry,
  });

  factory AppPreferences.fromJson(Map<String, Object?> json) {
    return AppPreferences(
      launchAtLogin: boolValue(json['launchAtLogin']),
      startMinimized: boolValue(json['startMinimized']),
      autoOpenAuthUrl: boolValue(json['autoOpenAuthUrl'], true),
      windowGeometry: WindowGeometry.tryFromJson(json['windowGeometry']),
    );
  }

  final bool launchAtLogin;
  final bool startMinimized;
  final bool autoOpenAuthUrl;
  final WindowGeometry? windowGeometry;

  Map<String, Object?> toJson() => {
    'launchAtLogin': launchAtLogin,
    'startMinimized': startMinimized,
    'autoOpenAuthUrl': autoOpenAuthUrl,
    if (windowGeometry != null) 'windowGeometry': windowGeometry!.toJson(),
  };

  AppPreferences copyWith({
    bool? launchAtLogin,
    bool? startMinimized,
    bool? autoOpenAuthUrl,
    Object? windowGeometry = _unset,
  }) {
    return AppPreferences(
      launchAtLogin: launchAtLogin ?? this.launchAtLogin,
      startMinimized: startMinimized ?? this.startMinimized,
      autoOpenAuthUrl: autoOpenAuthUrl ?? this.autoOpenAuthUrl,
      windowGeometry: identical(windowGeometry, _unset)
          ? this.windowGeometry
          : windowGeometry as WindowGeometry?,
    );
  }

  @override
  bool operator ==(Object other) {
    return identical(this, other) ||
        other is AppPreferences &&
            other.launchAtLogin == launchAtLogin &&
            other.startMinimized == startMinimized &&
            other.autoOpenAuthUrl == autoOpenAuthUrl &&
            other.windowGeometry == windowGeometry;
  }

  @override
  int get hashCode => Object.hash(
    launchAtLogin,
    startMinimized,
    autoOpenAuthUrl,
    windowGeometry,
  );
}
