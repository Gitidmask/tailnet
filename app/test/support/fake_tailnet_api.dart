import 'dart:async';

import 'package:tailnet/src/core/api.dart';
import 'package:tailnet/src/models/models.dart';

CoreStatus testStatus({
  CoreState state = CoreState.running,
  String backendState = 'Running',
  String error = '',
  String authUrl = '',
  String hostname = 'tailnet-pc',
  List<String> addresses = const ['100.64.0.1', 'fd7a:115c:a1e0::1'],
  String magicDnsSuffix = 'tail1234.ts.net',
  bool online = true,
  List<String> health = const [],
  List<String> routes = const [],
  List<Peer> peers = const [],
  String interfaceName = 'WLAN',
  bool interfaceAvailable = true,
  String interfaceError = '',
  String listenAddr = '127.0.0.1:7891',
  bool proxyListening = true,
  String proxyAddress = '127.0.0.1:7891',
  String proxyError = '',
  String exitNode = '',
  bool allowPublic = false,
  bool acceptRoutes = false,
  String hostnameConfig = '',
  String controlUrl = '',
  String stateDir = '',
  bool ephemeral = false,
  bool exitNodeAllowLanAccess = true,
  String dataDir = 'C:/Users/test/AppData/Roaming/tailnet',
  String configPath = 'C:/Users/test/AppData/Roaming/tailnet/config.json',
  String version = '0.1.0',
}) {
  return CoreStatus(
    state: state,
    backendState: backendState,
    error: error,
    authUrl: authUrl,
    hostname: hostname,
    addresses: addresses,
    magicDnsSuffix: magicDnsSuffix,
    online: online,
    health: health,
    routes: routes,
    peers: peers,
    config: Config(
      interfaceName: interfaceName,
      listenAddr: listenAddr,
      hostname: hostnameConfig,
      controlUrl: controlUrl,
      stateDir: stateDir,
      acceptRoutes: acceptRoutes,
      exitNode: exitNode,
      exitNodeAllowLanAccess: exitNodeAllowLanAccess,
      ephemeral: ephemeral,
      allowPublic: allowPublic,
    ),
    proxy: ProxyStatus(
      listening: proxyListening,
      address: proxyAddress,
      error: proxyError,
    ),
    interface: InterfaceStatus(
      name: interfaceName,
      index: interfaceName.isEmpty ? 0 : 12,
      available: interfaceAvailable,
      error: interfaceError,
    ),
    dataDir: dataDir,
    configPath: configPath,
    version: version,
  );
}

SettingsResponse testSettings({
  String interfaceName = 'WLAN',
  String listenAddr = '127.0.0.1:7891',
  String hostname = '',
  String authKey = '',
  String controlUrl = '',
  String stateDir = '',
  String exitNode = '',
  bool allowPublic = false,
  bool acceptRoutes = false,
  bool ephemeral = false,
  bool exitNodeAllowLanAccess = true,
  String dataDir = 'C:/Users/test/AppData/Roaming/tailnet',
  String configPath = 'C:/Users/test/AppData/Roaming/tailnet/config.json',
}) {
  return SettingsResponse(
    config: Config(
      interfaceName: interfaceName,
      listenAddr: listenAddr,
      hostname: hostname,
      authKey: authKey,
      controlUrl: controlUrl,
      stateDir: stateDir,
      acceptRoutes: acceptRoutes,
      exitNode: exitNode,
      exitNodeAllowLanAccess: exitNodeAllowLanAccess,
      ephemeral: ephemeral,
      allowPublic: allowPublic,
    ),
    dataDir: dataDir,
    configPath: configPath,
  );
}

const testInterfaces = [
  InterfaceInfo(
    name: 'WLAN',
    index: 12,
    addresses: ['192.168.1.20/24'],
    up: true,
  ),
  InterfaceInfo(
    name: 'Ethernet',
    index: 7,
    addresses: ['10.0.0.8/24'],
    up: true,
  ),
  InterfaceInfo(
    name: 'Loopback',
    index: 1,
    addresses: ['127.0.0.1/8'],
    up: true,
    loopback: true,
  ),
];

Config applyConfigPatch(Config config, Map<String, Object?> patch) {
  return Config(
    interfaceName: patch['interfaceName'] as String? ?? config.interfaceName,
    listenAddr: patch['listenAddr'] as String? ?? config.listenAddr,
    hostname: patch['hostname'] as String? ?? config.hostname,
    authKey: patch['authKey'] as String? ?? config.authKey,
    controlUrl: patch['controlUrl'] as String? ?? config.controlUrl,
    stateDir: patch['stateDir'] as String? ?? config.stateDir,
    acceptRoutes: patch['acceptRoutes'] as bool? ?? config.acceptRoutes,
    exitNode: patch['exitNode'] as String? ?? config.exitNode,
    exitNodeAllowLanAccess:
        patch['exitNodeAllowLanAccess'] as bool? ??
        config.exitNodeAllowLanAccess,
    ephemeral: patch['ephemeral'] as bool? ?? config.ephemeral,
    allowPublic: patch['allowPublic'] as bool? ?? config.allowPublic,
  );
}

class FakeTailnetApi implements TailnetApi {
  FakeTailnetApi({
    CoreStatus? status,
    SettingsResponse? settings,
    List<InterfaceInfo>? interfaces,
  }) : status = status ?? testStatus(),
       settings = settings ?? testSettings(),
       interfaces = interfaces ?? testInterfaces;

  CoreStatus status;
  SettingsResponse settings;
  List<InterfaceInfo> interfaces;

  Object? fetchStatusError;
  Object? fetchSettingsError;
  Object? fetchInterfacesError;
  Object? loginError;
  Object? logoutError;
  Object? updateSettingsError;
  Object? exitNodeError;
  Object? pingError;

  Duration statusDelay = Duration.zero;
  Duration pingDelay = Duration.zero;
  Duration updateSettingsDelay = Duration.zero;
  Completer<void>? statusGate;
  Completer<void>? pingGate;
  Completer<void>? updateSettingsGate;

  final List<Map<String, Object?>> settingsPatches = [];
  final List<String> exitNodeCalls = [];
  final List<String> pingCalls = [];
  final List<Map<String, Object?>> updateSettingsPatches = [];
  int loginCalls = 0;
  int logoutCalls = 0;
  int shutdownCalls = 0;
  int closeCalls = 0;
  int fetchStatusCalls = 0;
  int fetchSettingsCalls = 0;
  int fetchInterfacesCalls = 0;
  int activeStatusCalls = 0;
  int maxConcurrentStatusCalls = 0;

  PingResult pingResult = const PingResult(latencyMs: 12, direct: true);

  @override
  Future<CoreStatus> fetchStatus() async {
    fetchStatusCalls++;
    activeStatusCalls++;
    if (activeStatusCalls > maxConcurrentStatusCalls) {
      maxConcurrentStatusCalls = activeStatusCalls;
    }
    try {
      final gate = statusGate;
      if (gate != null) {
        await gate.future;
      }
      if (statusDelay > Duration.zero) {
        await Future<void>.delayed(statusDelay);
      }
      final error = fetchStatusError;
      if (error != null) {
        throw error;
      }
      return status;
    } finally {
      activeStatusCalls--;
    }
  }

  @override
  Future<List<InterfaceInfo>> fetchInterfaces() async {
    fetchInterfacesCalls++;
    final error = fetchInterfacesError;
    if (error != null) {
      throw error;
    }
    return interfaces;
  }

  @override
  Future<SettingsResponse> fetchSettings() async {
    fetchSettingsCalls++;
    final error = fetchSettingsError;
    if (error != null) {
      throw error;
    }
    return settings;
  }

  @override
  Future<CoreStatus> updateSettings(Map<String, Object?> patch) async {
    settingsPatches.add(patch);
    updateSettingsPatches.add(patch);
    final gate = updateSettingsGate;
    if (gate != null) {
      await gate.future;
    }
    if (updateSettingsDelay > Duration.zero) {
      await Future<void>.delayed(updateSettingsDelay);
    }
    final error = updateSettingsError;
    if (error != null) {
      throw error;
    }
    final config = applyConfigPatch(status.config, patch);
    status = status.copyWith(config: config);
    settings = settings.copyWith(config: config);
    return status;
  }

  @override
  Future<void> login() async {
    loginCalls++;
    final error = loginError;
    if (error != null) {
      throw error;
    }
  }

  @override
  Future<void> logout() async {
    logoutCalls++;
    final error = logoutError;
    if (error != null) {
      throw error;
    }
    final config = status.config.copyWith(authKey: '');
    status = status.copyWith(config: config);
    settings = settings.copyWith(config: config);
  }

  @override
  Future<CoreStatus> setExitNode(String exitNode) async {
    exitNodeCalls.add(exitNode);
    final error = exitNodeError;
    if (error != null) {
      throw error;
    }
    final config = status.config.copyWith(exitNode: exitNode);
    status = status.copyWith(config: config);
    settings = settings.copyWith(config: config);
    return status;
  }

  @override
  Future<PingResult> ping(String address) async {
    pingCalls.add(address);
    final gate = pingGate;
    if (gate != null) {
      await gate.future;
    }
    if (pingDelay > Duration.zero) {
      await Future<void>.delayed(pingDelay);
    }
    final error = pingError;
    if (error != null) {
      throw error;
    }
    return pingResult;
  }

  @override
  Future<void> shutdown() async {
    shutdownCalls++;
  }

  @override
  void close() {
    closeCalls++;
  }
}
