import 'package:flutter/foundation.dart';
import 'package:tailnet/src/models/core_status.dart';
import 'package:tailnet/src/models/json_utils.dart';

@immutable
class MemoryHealth {
  const MemoryHealth({
    this.allocBytes = 0,
    this.heapAllocBytes = 0,
    this.sysBytes = 0,
    this.numGC = 0,
    this.limitBytes = 0,
  });

  factory MemoryHealth.fromJson(Map<String, Object?> json) {
    return MemoryHealth(
      allocBytes: intValue(json['allocBytes']),
      heapAllocBytes: intValue(json['heapAllocBytes']),
      sysBytes: intValue(json['sysBytes']),
      numGC: intValue(json['numGC']),
      limitBytes: intValue(json['limitBytes']),
    );
  }

  final int allocBytes;
  final int heapAllocBytes;
  final int sysBytes;
  final int numGC;
  final int limitBytes;
}

@immutable
class CoreHealth {
  const CoreHealth({
    this.ok = false,
    this.version = '',
    this.state = CoreState.unknown,
    this.online = false,
    this.interfaceAvailable = false,
    this.proxyListening = false,
    this.protocols = const ['http', 'socks5'],
    this.forwardsListening = 0,
    this.forwardsTotal = 0,
    this.error = '',
    this.memory = const MemoryHealth(),
  });

  factory CoreHealth.fromJson(Map<String, Object?> json) {
    final rawProtocols = json['protocols'];
    return CoreHealth(
      ok: boolValue(json['ok']),
      version: stringValue(json['version']),
      state: CoreState.fromWire(json['state']),
      online: boolValue(json['online']),
      interfaceAvailable: boolValue(json['interfaceAvailable']),
      proxyListening: boolValue(json['proxyListening']),
      protocols: rawProtocols is List
          ? stringListValue(rawProtocols)
          : const ['http', 'socks5'],
      forwardsListening: intValue(json['forwardsListening']),
      forwardsTotal: intValue(json['forwardsTotal']),
      error: stringValue(json['error']),
      memory: MemoryHealth.fromJson(mapValue(json['memory'])),
    );
  }

  final bool ok;
  final String version;
  final CoreState state;
  final bool online;
  final bool interfaceAvailable;
  final bool proxyListening;
  final List<String> protocols;
  final int forwardsListening;
  final int forwardsTotal;
  final String error;
  final MemoryHealth memory;

  bool get hasError => error.trim().isNotEmpty || !ok;
}
