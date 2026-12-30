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
  String authKey = '',
  bool interfaceAvailable = true,
  String interfaceError = '',
  String listenAddr = '127.0.0.1:7891',
  bool proxyListening = true,
  String proxyAddress = '127.0.0.1:7891',
  String proxyError = '',
  List<String> proxyProtocols = const ['http', 'socks5'],
  String exitNode = '',
  bool allowPublic = false,
  bool acceptRoutes = false,
  String hostnameConfig = '',
  String controlUrl = '',
  String stateDir = '',
  bool ephemeral = false,
  bool exitNodeAllowLanAccess = true,
  List<ForwardRule> forwards = const [],
  ProxyAuthConfig proxyAuth = const ProxyAuthConfig(),
  SecretPresence? secrets,
  List<ForwardStatus> forwardStatuses = const [],
  String dataDir = 'C:/Users/test/AppData/Roaming/tailnet',
  String configPath = 'C:/Users/test/AppData/Roaming/tailnet/config.json',
  String version = '0.1.0',
}) {
  final presence =
      secrets ??
      SecretPresence(
        authKeySet: authKey.isNotEmpty,
        proxyPasswordSet: proxyAuth.password.isNotEmpty,
      );
  final resolvedForwardStatuses = forwardStatuses.isNotEmpty
      ? forwardStatuses
      : [
          for (final rule in forwards)
            ForwardStatus(
              listen: rule.listen,
              target: rule.target,
              listening: proxyListening,
            ),
        ];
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
    exitNode: exitNode,
    forwards: resolvedForwardStatuses,
    config: Config(
      interfaceName: interfaceName,
      listenAddr: listenAddr,
      hostname: hostnameConfig,
      authKey: authKey,
      controlUrl: controlUrl,
      stateDir: stateDir,
      acceptRoutes: acceptRoutes,
      exitNode: exitNode,
      exitNodeAllowLanAccess: exitNodeAllowLanAccess,
      ephemeral: ephemeral,
      allowPublic: allowPublic,
      forwards: forwards,
      proxyAuth: proxyAuth,
    ),
    secrets: presence,
    proxy: ProxyStatus(
      listening: proxyListening,
      address: proxyAddress,
      error: proxyError,
      protocols: proxyProtocols,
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

CoreHealth testHealth({
  bool ok = true,
  String version = '0.1.0',
  CoreState state = CoreState.running,
  bool online = true,
  bool interfaceAvailable = true,
  bool proxyListening = true,
  List<String> protocols = const ['http', 'socks5'],
  int forwardsListening = 0,
  int forwardsTotal = 0,
  String error = '',
  MemoryHealth memory = const MemoryHealth(
    allocBytes: 8 * 1024 * 1024,
    heapAllocBytes: 12 * 1024 * 1024,
    sysBytes: 24 * 1024 * 1024,
    numGC: 3,
    limitBytes: 512 * 1024 * 1024,
  ),
}) {
  return CoreHealth(
    ok: ok,
    version: version,
    state: state,
    online: online,
    interfaceAvailable: interfaceAvailable,
    proxyListening: proxyListening,
    protocols: protocols,
    forwardsListening: forwardsListening,
    forwardsTotal: forwardsTotal,
    error: error,
    memory: memory,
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
  List<ForwardRule> forwards = const [],
  ProxyAuthConfig proxyAuth = const ProxyAuthConfig(),
  SecretPresence? secrets,
  String dataDir = 'C:/Users/test/AppData/Roaming/tailnet',
  String configPath = 'C:/Users/test/AppData/Roaming/tailnet/config.json',
}) {
  final presence =
      secrets ??
      SecretPresence(
        authKeySet: authKey.isNotEmpty,
        proxyPasswordSet: proxyAuth.password.isNotEmpty,
      );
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
      forwards: forwards,
      proxyAuth: proxyAuth,
    ),
    secrets: presence,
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
    isDefault: true,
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
  final rawForwards = patch['forwards'];
  final rawProxyAuth = patch['proxyAuth'];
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
    forwards: rawForwards is List
        ? [
            for (final item in rawForwards)
              if (item is Map)
                ForwardRule(
                  listen: '${item['listen'] ?? ''}',
                  target: '${item['target'] ?? ''}',
                ),
          ]
        : config.forwards,
    proxyAuth: rawProxyAuth is Map
        ? ProxyAuthConfig(
            username: '${rawProxyAuth['username'] ?? ''}',
            password: '${rawProxyAuth['password'] ?? ''}',
            passwordFile: '${rawProxyAuth['passwordFile'] ?? ''}',
          )
        : config.proxyAuth,
  );
}

class FakeTailnetApi implements TailnetApi {
  FakeTailnetApi({
    CoreStatus? status,
    CoreHealth? health,
    SettingsResponse? settings,
    List<InterfaceInfo>? interfaces,
  }) : status = status ?? testStatus(),
       health = health ?? testHealth(),
       settings = settings ?? testSettings(),
       interfaces = interfaces ?? testInterfaces;

  CoreStatus status;
  CoreHealth health;
  SettingsResponse settings;
  List<InterfaceInfo> interfaces;

  Object? fetchStatusError;
  Object? fetchHealthError;
  Object? fetchSettingsError;
  Object? fetchInterfacesError;
  Object? loginError;
  Object? logoutError;
  Object? updateSettingsError;
  Object? exitNodeError;
  Object? pingError;
  Object? fetchSecurityError;
  Object? setupAdminError;
  Object? unlockAdminError;
  Object? resetSecurityError;
  final Map<String, Object?> pingErrors = {};
  final Map<String, PingResult> pingResults = {};
  final Map<String, Completer<void>> pingGates = {};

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
  int fetchHealthCalls = 0;
  int fetchSettingsCalls = 0;
  int fetchInterfacesCalls = 0;
  int setupCalls = 0;
  int unlockCalls = 0;
  int resetCalls = 0;
  int activeStatusCalls = 0;
  int maxConcurrentStatusCalls = 0;
  int activePingCalls = 0;
  int maxConcurrentPingCalls = 0;

  PingResult pingResult = const PingResult(latencyMs: 12, direct: true);
  bool adminSession = true;
  bool passwordConfigured = true;
  String adminPassword = '';

  @override
  bool get hasAdminSession => adminSession;

  void _requireAdmin() {
    if (!adminSession) {
      throw const ApiException(
        'administrator password required',
        statusCode: 403,
      );
    }
  }

  SecretPresence _secretsFor(Config config) {
    return SecretPresence(
      authKeySet: config.authKey.isNotEmpty,
      proxyPasswordSet: config.proxyAuth.password.isNotEmpty,
    );
  }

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
  Future<CoreHealth> fetchHealth() async {
    fetchHealthCalls++;
    final error = fetchHealthError;
    if (error != null) {
      throw error;
    }
    return health;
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
  Future<SecurityStatus> fetchSecurity() async {
    final error = fetchSecurityError;
    if (error != null) {
      throw error;
    }
    return SecurityStatus(passwordConfigured: passwordConfigured);
  }

  @override
  Future<void> setupAdminPassword(String password) async {
    setupCalls++;
    final error = setupAdminError;
    if (error != null) {
      throw error;
    }
    if (passwordConfigured) {
      throw const ApiException(
        'administrator password is already configured',
        statusCode: 409,
      );
    }
    if (password.length < 8) {
      throw const ApiException(
        'administrator password must be 8 to 256 bytes and not blank',
        statusCode: 400,
      );
    }
    adminPassword = password;
    passwordConfigured = true;
    adminSession = true;
  }

  @override
  Future<void> unlockAdmin(String password) async {
    unlockCalls++;
    final error = unlockAdminError;
    if (error != null) {
      throw error;
    }
    if (!passwordConfigured) {
      throw const ApiException(
        'administrator password is not configured',
        statusCode: 409,
      );
    }
    if (password != adminPassword) {
      throw const ApiException(
        'invalid administrator password',
        statusCode: 403,
      );
    }
    adminSession = true;
  }

  @override
  Future<void> resetSecurity() async {
    resetCalls++;
    final error = resetSecurityError;
    if (error != null) {
      throw error;
    }
    passwordConfigured = false;
    adminPassword = '';
    adminSession = false;
    status = testStatus(
      state: CoreState.unconfigured,
      backendState: '',
      online: false,
      interfaceName: '',
      interfaceAvailable: false,
      proxyListening: false,
    );
    settings = testSettings(interfaceName: '');
  }

  @override
  Future<CoreStatus> updateSettings(Map<String, Object?> patch) async {
    _requireAdmin();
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
    final secrets = _secretsFor(config);
    status = status.copyWith(
      config: config,
      secrets: secrets,
      exitNode: config.exitNode,
      forwards: [
        for (final rule in config.forwards)
          ForwardStatus(
            listen: rule.listen,
            target: rule.target,
            listening: status.proxy.listening,
          ),
      ],
    );
    settings = settings.copyWith(config: config, secrets: secrets);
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
    _requireAdmin();
    logoutCalls++;
    final error = logoutError;
    if (error != null) {
      throw error;
    }
    final config = status.config.copyWith(authKey: '');
    final secrets = SecretPresence(
      authKeySet: false,
      proxyPasswordSet: status.secrets.proxyPasswordSet,
    );
    status = status.copyWith(config: config, secrets: secrets);
    settings = settings.copyWith(config: config, secrets: secrets);
  }

  @override
  Future<CoreStatus> setExitNode(String exitNode) async {
    _requireAdmin();
    exitNodeCalls.add(exitNode);
    final error = exitNodeError;
    if (error != null) {
      throw error;
    }
    final config = status.config.copyWith(exitNode: exitNode);
    status = status.copyWith(config: config, exitNode: exitNode);
    settings = settings.copyWith(config: config, secrets: status.secrets);
    return status;
  }

  @override
  Future<PingResult> ping(String address) async {
    pingCalls.add(address);
    activePingCalls++;
    if (activePingCalls > maxConcurrentPingCalls) {
      maxConcurrentPingCalls = activePingCalls;
    }
    try {
      final gate = pingGates[address] ?? pingGate;
      if (gate != null) {
        await gate.future;
      }
      if (pingDelay > Duration.zero) {
        await Future<void>.delayed(pingDelay);
      }
      final error = pingErrors[address] ?? pingError;
      if (error != null) {
        throw error;
      }
      return pingResults[address] ?? pingResult;
    } finally {
      activePingCalls--;
    }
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
