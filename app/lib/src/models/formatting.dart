import 'package:tailnet/src/models/core_status.dart';
import 'package:tailnet/src/models/health.dart';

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
