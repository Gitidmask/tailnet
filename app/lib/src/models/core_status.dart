import 'package:flutter/foundation.dart';
import 'package:tailnet/src/models/config.dart';
import 'package:tailnet/src/models/json_utils.dart';
import 'package:tailnet/src/models/security.dart';

enum CoreState {
  unconfigured('unconfigured', '未配置'),
  starting('starting', '启动中'),
  needsLogin('needs_login', '需要登录'),
  needsApproval('needs_approval', '需要审批'),
  running('running', '已连接'),
  stopped('stopped', '已停止'),
  failed('failed', '失败'),
  unknown('', '未知');

  const CoreState(this.wire, this.label);

  final String wire;
  final String label;

  static CoreState fromWire(Object? value) {
    for (final state in values) {
      if (state != unknown && state.wire == value) {
        return state;
      }
    }
    return unknown;
  }

  bool get isConnected => this == running;
}

@immutable
class Peer {
  const Peer({
    this.id = '',
    this.hostname = '',
    this.os = '',
    this.online = false,
    this.active = false,
    this.direct = false,
    this.peerRelay = '',
    this.relay = '',
    this.relayName = '',
    this.exitNodeOption = false,
    this.exitNode = false,
    this.rxBytes = 0,
    this.txBytes = 0,
    this.lastSeen = '',
    this.addresses = const [],
  });

  factory Peer.fromJson(Map<String, Object?> json) {
    return Peer(
      id: stringValue(json['id']),
      hostname: stringValue(json['hostname']),
      os: stringValue(json['os']),
      online: boolValue(json['online']),
      active: boolValue(json['active']),
      direct: boolValue(json['direct']),
      peerRelay: stringValue(json['peerRelay']),
      relay: stringValue(json['relay']),
      relayName: stringValue(json['relayName']),
      exitNodeOption: boolValue(json['exitNodeOption']),
      exitNode: boolValue(json['exitNode']),
      rxBytes: intValue(json['rxBytes']),
      txBytes: intValue(json['txBytes']),
      lastSeen: stringValue(json['lastSeen']),
      addresses: stringListValue(json['addresses']),
    );
  }

  final String id;
  final String hostname;
  final String os;
  final bool online;
  final bool active;
  final bool direct;
  final String peerRelay;
  final String relay;
  final String relayName;
  final bool exitNodeOption;
  final bool exitNode;
  final int rxBytes;
  final int txBytes;
  final String lastSeen;
  final List<String> addresses;

  String get relayLabel => relayName.isNotEmpty ? relayName : relay;

  bool get hasRelay =>
      peerRelay.isNotEmpty || relay.isNotEmpty || relayName.isNotEmpty;

  String? get primaryAddress => addresses.isEmpty ? null : addresses.first;

  bool get hasTraffic => rxBytes > 0 || txBytes > 0;
}

@immutable
class ProxyStatus {
  const ProxyStatus({
    this.listening = false,
    this.address = '',
    this.error = '',
    this.protocols = const ['http', 'socks5'],
  });

  factory ProxyStatus.fromJson(Map<String, Object?> json) {
    final rawProtocols = json['protocols'];
    return ProxyStatus(
      listening: boolValue(json['listening']),
      address: stringValue(json['address']),
      error: stringValue(json['error']),
      protocols: rawProtocols is List
          ? stringListValue(rawProtocols)
          : const ['http', 'socks5'],
    );
  }

  final bool listening;
  final String address;
  final String error;
  final List<String> protocols;

  bool get hasError => error.trim().isNotEmpty;
}

@immutable
class ForwardStatus {
  const ForwardStatus({
    this.listen = '',
    this.target = '',
    this.listening = false,
    this.error = '',
  });

  factory ForwardStatus.fromJson(Map<String, Object?> json) {
    return ForwardStatus(
      listen: stringValue(json['listen']),
      target: stringValue(json['target']),
      listening: boolValue(json['listening']),
      error: stringValue(json['error']),
    );
  }

  final String listen;
  final String target;
  final bool listening;
  final String error;

  bool get hasError => error.trim().isNotEmpty;
}

@immutable
class InterfaceStatus {
  const InterfaceStatus({
    this.name = '',
    this.index = 0,
    this.available = false,
    this.error = '',
  });

  factory InterfaceStatus.fromJson(Map<String, Object?> json) {
    return InterfaceStatus(
      name: stringValue(json['name']),
      index: intValue(json['index']),
      available: boolValue(json['available']),
      error: stringValue(json['error']),
    );
  }

  final String name;
  final int index;
  final bool available;
  final String error;
}

@immutable
class CoreStatus {
  const CoreStatus({
    this.state = CoreState.unknown,
    this.backendState = '',
    this.error = '',
    this.authUrl = '',
    this.hostname = '',
    this.addresses = const [],
    this.magicDnsSuffix = '',
    this.online = false,
    this.health = const [],
    this.routes = const [],
    this.peers = const [],
    this.exitNode = '',
    this.forwards = const [],
    this.config = const Config(),
    this.secrets = const SecretPresence(),
    this.proxy = const ProxyStatus(),
    this.interface = const InterfaceStatus(),
    this.dataDir = '',
    this.configPath = '',
    this.version = '',
  });

  factory CoreStatus.fromJson(Map<String, Object?> json) {
    final config = Config.fromJson(mapValue(json['config']));
    final rawExitNode = json['exitNode'];
    final rawForwards = json['forwards'];
    return CoreStatus(
      state: CoreState.fromWire(json['state']),
      backendState: stringValue(json['backendState']),
      error: stringValue(json['error']),
      authUrl: stringValue(json['authUrl']),
      hostname: stringValue(json['hostname']),
      addresses: stringListValue(json['addresses']),
      magicDnsSuffix: stringValue(json['magicDnsSuffix']),
      online: boolValue(json['online']),
      health: stringListValue(json['health']),
      routes: stringListValue(json['routes']),
      peers: [
        for (final item in mapListValue(json['peers'])) Peer.fromJson(item),
      ],
      exitNode: rawExitNode is String ? rawExitNode : config.exitNode,
      forwards: rawForwards is List
          ? [
              for (final item in mapListValue(rawForwards))
                ForwardStatus.fromJson(item),
            ]
          : [
              for (final rule in config.forwards)
                ForwardStatus(listen: rule.listen, target: rule.target),
            ],
      config: config,
      secrets: SecretPresence.fromJson(mapValue(json['secrets'])),
      proxy: ProxyStatus.fromJson(mapValue(json['proxy'])),
      interface: InterfaceStatus.fromJson(mapValue(json['interface'])),
      dataDir: stringValue(json['dataDir']),
      configPath: stringValue(json['configPath']),
      version: stringValue(json['version']),
    );
  }

  final CoreState state;
  final String backendState;
  final String error;
  final String authUrl;
  final String hostname;
  final List<String> addresses;
  final String magicDnsSuffix;
  final bool online;
  final List<String> health;
  final List<String> routes;
  final List<Peer> peers;
  final String exitNode;
  final List<ForwardStatus> forwards;
  final Config config;
  final SecretPresence secrets;
  final ProxyStatus proxy;
  final InterfaceStatus interface;
  final String dataDir;
  final String configPath;
  final String version;

  bool get isRunning => state == CoreState.running;

  bool get hasError => error.trim().isNotEmpty || state == CoreState.failed;

  bool get hasInterface => config.interfaceName.trim().isNotEmpty;

  List<Peer> get onlinePeers =>
      peers.where((peer) => peer.online).toList(growable: false);

  List<Peer> get offlinePeers =>
      peers.where((peer) => !peer.online).toList(growable: false);

  List<Peer> get exitNodeOptions =>
      peers.where((peer) => peer.exitNodeOption).toList(growable: false);

  String get effectiveExitNode {
    final root = exitNode.trim();
    return root.isNotEmpty ? root : config.exitNode.trim();
  }

  CoreStatus copyWith({
    CoreState? state,
    String? backendState,
    String? error,
    String? authUrl,
    String? hostname,
    List<String>? addresses,
    String? magicDnsSuffix,
    bool? online,
    List<String>? health,
    List<String>? routes,
    List<Peer>? peers,
    String? exitNode,
    List<ForwardStatus>? forwards,
    Config? config,
    SecretPresence? secrets,
    ProxyStatus? proxy,
    InterfaceStatus? interface,
    String? dataDir,
    String? configPath,
    String? version,
  }) {
    return CoreStatus(
      state: state ?? this.state,
      backendState: backendState ?? this.backendState,
      error: error ?? this.error,
      authUrl: authUrl ?? this.authUrl,
      hostname: hostname ?? this.hostname,
      addresses: addresses ?? this.addresses,
      magicDnsSuffix: magicDnsSuffix ?? this.magicDnsSuffix,
      online: online ?? this.online,
      health: health ?? this.health,
      routes: routes ?? this.routes,
      peers: peers ?? this.peers,
      exitNode: exitNode ?? this.exitNode,
      forwards: forwards ?? this.forwards,
      config: config ?? this.config,
      secrets: secrets ?? this.secrets,
      proxy: proxy ?? this.proxy,
      interface: interface ?? this.interface,
      dataDir: dataDir ?? this.dataDir,
      configPath: configPath ?? this.configPath,
      version: version ?? this.version,
    );
  }
}
