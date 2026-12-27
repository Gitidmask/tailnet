import 'dart:math' as math;

import 'package:flutter/foundation.dart';
import 'package:tailnet/src/models/json_utils.dart';

@immutable
class PingResult {
  const PingResult({
    this.latencyMs = 0,
    this.direct = false,
    this.peerRelay = '',
    this.relay = '',
    this.relayName = '',
  });

  factory PingResult.fromJson(Map<String, Object?> json) {
    final rawLatency = json['latencyMs'];
    final latency = rawLatency is num && rawLatency.isFinite && rawLatency > 0
        ? math.max(1, rawLatency.round())
        : 0;
    return PingResult(
      latencyMs: latency,
      direct: boolValue(json['direct']),
      peerRelay: stringValue(json['peerRelay']),
      relay: stringValue(json['relay']),
      relayName: stringValue(json['relayName']),
    );
  }

  final int latencyMs;
  final bool direct;
  final String peerRelay;
  final String relay;
  final String relayName;

  String get relayLabel => relayName.isNotEmpty ? relayName : relay;
}
