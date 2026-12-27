import 'package:tailnet/src/models/core_status.dart';
import 'package:tailnet/src/models/health.dart';
import 'package:tailnet/src/models/ping_result.dart';

const _relayCities = <String, String>{
  'nyc': '纽约',
  'sfo': '旧金山',
  'sin': '新加坡',
  'fra': '法兰克福',
  'syd': '悉尼',
  'bom': '孟买',
  'tok': '东京',
  'tyo': '东京',
  'lhr': '伦敦',
  'dfw': '达拉斯',
  'sea': '西雅图',
  'sao': '圣保罗',
  'ord': '芝加哥',
  'den': '丹佛',
  'ams': '阿姆斯特丹',
  'jnb': '约翰内斯堡',
  'mia': '迈阿密',
  'lax': '洛杉矶',
  'par': '巴黎',
  'mad': '马德里',
  'hkg': '香港',
  'tor': '多伦多',
  'waw': '华沙',
  'dbi': '迪拜',
  'nai': '内罗毕',
  'nue': '纽伦堡',
  'iad': '华盛顿',
  'hel': '赫尔辛基',
};

String formatBytes(int bytes) {
  if (bytes <= 0) {
    return '0 B';
  }
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  var value = bytes.toDouble();
  var unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  if (unit == 0) {
    return '$bytes B';
  }
  final digits = value >= 100 ? 0 : (value >= 10 ? 1 : 2);
  return '${value.toStringAsFixed(digits)} ${units[unit]}';
}

String formatLastSeen(String value) {
  final text = value.trim();
  if (text.isEmpty) {
    return '';
  }
  final parsed = DateTime.tryParse(text);
  if (parsed == null) {
    return text;
  }
  final local = parsed.toLocal();
  String two(int part) => part.toString().padLeft(2, '0');
  return '${local.year}-${two(local.month)}-${two(local.day)} '
      '${two(local.hour)}:${two(local.minute)}';
}

String relayCityLabel({
  String relay = '',
  String relayName = '',
  String peerRelay = '',
}) {
  if (peerRelay.trim().isNotEmpty) {
    return '';
  }
  final code = relay.trim().toLowerCase();
  final city = _relayCities[code];
  if (city != null) {
    return city;
  }
  final name = relayName.trim();
  if (name.isEmpty || name.toLowerCase() == code) {
    return '';
  }
  return name;
}

String formatPeerConnection(Peer peer, {PingResult? ping}) {
  if (!peer.online) {
    return '离线';
  }
  if (ping == null) {
    return _formatConnection(
      direct: peer.direct,
      hasRelay: peer.hasRelay,
      relay: peer.relay,
      relayName: peer.relayName,
      peerRelay: peer.peerRelay,
      active: peer.active,
    );
  }
  if (ping.direct) {
    return _formatConnection(
      direct: true,
      hasRelay: false,
      latencyMs: ping.latencyMs,
    );
  }
  final hasPingRelay =
      ping.peerRelay.trim().isNotEmpty ||
      ping.relay.trim().isNotEmpty ||
      ping.relayName.trim().isNotEmpty;
  if (hasPingRelay) {
    return _formatConnection(
      direct: false,
      hasRelay: true,
      relay: ping.relay,
      relayName: ping.relayName,
      peerRelay: ping.peerRelay,
      latencyMs: ping.latencyMs,
    );
  }
  return _formatConnection(
    direct: false,
    hasRelay: peer.hasRelay,
    relay: peer.relay,
    relayName: peer.relayName,
    peerRelay: peer.peerRelay,
    latencyMs: ping.latencyMs,
  );
}

String _formatConnection({
  required bool direct,
  required bool hasRelay,
  String relay = '',
  String relayName = '',
  String peerRelay = '',
  int? latencyMs,
  bool active = false,
}) {
  final hasLatency = latencyMs != null && latencyMs > 0;
  if (direct) {
    return hasLatency ? '直连 · ${latencyMs}ms' : '直连';
  }
  if (!hasLatency && !hasRelay) {
    return active ? '在线 · 活跃' : '在线';
  }
  final prefix = hasLatency ? '中继 · ${latencyMs}ms' : '中继';
  final city = hasRelay
      ? relayCityLabel(relay: relay, relayName: relayName, peerRelay: peerRelay)
      : '';
  if (city.isEmpty) {
    return prefix;
  }
  return hasLatency ? '$prefix $city' : '$prefix · $city';
}

String buildHealthSummary({
  required CoreStatus? status,
  required CoreHealth? health,
}) {
  final version = (health?.version.trim().isNotEmpty ?? false)
      ? health!.version.trim()
      : (status?.version.trim() ?? '');
  final state = health != null && health.state != CoreState.unknown
      ? health.state
      : (status?.state ?? CoreState.unknown);
  final interfaceAvailable =
      health?.interfaceAvailable ?? status?.interface.available ?? false;
  final proxyListening =
      health?.proxyListening ?? status?.proxy.listening ?? false;
  final protocols = (health?.protocols.isNotEmpty ?? false)
      ? health!.protocols
      : (status?.proxy.protocols ?? const <String>[]);
  final forwardsListening =
      health?.forwardsListening ??
      (status?.forwards.where((item) => item.listening).length ?? 0);
  final forwardsTotal = health?.forwardsTotal ?? (status?.forwards.length ?? 0);
  final parts = <String>[
    if (version.isNotEmpty) '版本 v$version',
    '状态 ${state.label}',
    '网卡 ${interfaceAvailable ? '可用' : '不可用'}',
    '代理 ${proxyListening ? '监听中' : '未监听'}',
    if (protocols.isNotEmpty) '协议 ${protocols.join('/')}',
    '转发 $forwardsListening/$forwardsTotal',
  ];
  final memory = health?.memory;
  if (memory != null && (memory.heapAllocBytes > 0 || memory.limitBytes > 0)) {
    final heap = formatBytes(memory.heapAllocBytes);
    final limit = memory.limitBytes > 0
        ? ' / ${formatBytes(memory.limitBytes)}'
        : '';
    parts.add('内存 $heap$limit');
  }
  final error = health?.error.trim() ?? '';
  if (error.isNotEmpty) {
    parts.add('健康错误 $error');
  }
  return parts.join(' · ');
}
