import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:prism_ui/icons/icons.dart';
import 'package:prism_ui/prism_ui.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/tailnet_controller.dart';
import 'package:tailnet/src/ui/glyphs.dart';
import 'package:tailnet/src/ui/widgets/admin_password_dialog.dart';
import 'package:tailnet/src/ui/widgets/common.dart';
import 'package:tailnet/src/ui/widgets/option_picker.dart';

sealed class _PingState {
  const _PingState();
}

class _PingPending extends _PingState {
  const _PingPending();
}

class _PingSuccess extends _PingState {
  const _PingSuccess(this.result);

  final PingResult result;
}

class _PingFailure extends _PingState {
  const _PingFailure(this.message);

  final String message;
}

class DevicesPage extends ConsumerStatefulWidget {
  const DevicesPage({super.key});

  @override
  ConsumerState<DevicesPage> createState() => _DevicesPageState();
}

class _DevicesPageState extends ConsumerState<DevicesPage> {
  static const int _pingAllConcurrency = 3;
  static const int _autoPingConcurrency = 3;
  static const Duration _autoPingInterval = Duration(seconds: 25);
  static const Duration _autoPingTimeout = Duration(seconds: 3);

  final Map<String, _PingState> _pings = {};
  final Set<String> _exitBusy = {};
  final TextEditingController _manualExitNode = TextEditingController();
  String? _manualExitNodeError;
  String? _actionError;
  bool _pingAllRunning = false;
  int _pingAllTotal = 0;
  int _pingAllCompleted = 0;
  int _pingAllGeneration = 0;
  String? _pingAllSummary;
  bool _refreshing = false;
  Timer? _autoPingTimer;
  int _autoPingGeneration = 0;
  bool _autoPingRunning = false;

  @override
  void initState() {
    super.initState();
    _autoPingTimer = Timer.periodic(_autoPingInterval, (_) {
      unawaited(_autoPingOnlinePeers());
    });
  }

  @override
  void dispose() {
    _autoPingTimer?.cancel();
    _autoPingTimer = null;
    _autoPingGeneration++;
    _manualExitNode.dispose();
    super.dispose();
  }

  Future<void> _ping(Peer peer) async {
    final address = peer.primaryAddress;
    if (address == null ||
        address.isEmpty ||
        _pings[address] is _PingPending ||
        _pingAllRunning) {
      return;
    }
    _autoPingGeneration++;
    setState(() {
      _actionError = null;
      _pings[address] = const _PingPending();
    });
    try {
      final result = await ref
          .read(tailnetControllerProvider.notifier)
          .ping(address);
      if (!mounted) {
        return;
      }
      setState(() => _pings[address] = _PingSuccess(result));
    } catch (error) {
      if (!mounted) {
        return;
      }
      setState(() => _pings[address] = _PingFailure(errorTextOf(error)));
    }
  }

  Future<void> _refreshStatus() async {
    if (_refreshing) {
      return;
    }
    setState(() {
      _refreshing = true;
      _actionError = null;
    });
    try {
      await ref.read(tailnetControllerProvider.notifier).refreshStatus();
    } catch (error) {
      if (mounted) {
        setState(() => _actionError = errorTextOf(error));
      }
    } finally {
      if (mounted) {
        setState(() => _refreshing = false);
      }
    }
  }

  Future<void> _startPingAll(List<Peer> online) async {
    if (_pingAllRunning) {
      return;
    }
    _autoPingGeneration++;
    final targets = <Peer>[];
    final seen = <String>{};
    for (final peer in online) {
      final address = peer.primaryAddress;
      if (address != null && address.isNotEmpty && seen.add(address)) {
        targets.add(peer);
      }
    }
    if (targets.isEmpty) {
      return;
    }
    final generation = ++_pingAllGeneration;
    setState(() {
      _pingAllRunning = true;
      _pingAllTotal = targets.length;
      _pingAllCompleted = 0;
      _pingAllSummary = '测速中 0/${targets.length}';
      _actionError = null;
      for (final peer in targets) {
        _pings[peer.primaryAddress!] = const _PingPending();
      }
    });

    var nextIndex = 0;
    Future<void> worker() async {
      while (true) {
        if (!mounted ||
            generation != _pingAllGeneration ||
            nextIndex >= targets.length) {
          return;
        }
        final peer = targets[nextIndex++];
        final address = peer.primaryAddress!;
        try {
          final result = await ref
              .read(tailnetControllerProvider.notifier)
              .ping(address);
          if (!mounted || generation != _pingAllGeneration) {
            return;
          }
          setState(() {
            _pings[address] = _PingSuccess(result);
            _pingAllCompleted++;
            _pingAllSummary = '测速中 $_pingAllCompleted/$_pingAllTotal';
          });
        } catch (error) {
          if (!mounted || generation != _pingAllGeneration) {
            return;
          }
          setState(() {
            _pings[address] = _PingFailure(errorTextOf(error));
            _pingAllCompleted++;
            _pingAllSummary = '测速中 $_pingAllCompleted/$_pingAllTotal';
          });
        }
      }
    }

    final workerCount = math.min(_pingAllConcurrency, targets.length);
    await Future.wait([
      for (var index = 0; index < workerCount; index++) worker(),
    ]);
    if (!mounted || generation != _pingAllGeneration) {
      return;
    }
    setState(() {
      _pingAllRunning = false;
      _pingAllSummary = '全部测速完成：$_pingAllCompleted/$_pingAllTotal';
    });
  }

  void _cancelPingAll() {
    if (!_pingAllRunning) {
      return;
    }
    _pingAllGeneration++;
    setState(() {
      _pingAllRunning = false;
      _pingAllSummary = '已取消测速';
      final pending = [
        for (final entry in _pings.entries)
          if (entry.value is _PingPending) entry.key,
      ];
      for (final key in pending) {
        _pings.remove(key);
      }
    });
  }

  Future<void> _autoPingOnlinePeers() async {
    if (!mounted || _autoPingRunning || _pingAllRunning) {
      return;
    }
    final status = ref.read(tailnetControllerProvider).status;
    if (status == null || !status.online) {
      return;
    }
    final targets = <Peer>[];
    final seen = <String>{};
    for (final peer in status.peers) {
      if (!peer.online) {
        continue;
      }
      final address = peer.primaryAddress?.trim() ?? '';
      if (address.isEmpty ||
          !seen.add(address) ||
          _pings[address] is _PingPending) {
        continue;
      }
      targets.add(peer);
    }
    if (targets.isEmpty) {
      return;
    }

    _autoPingRunning = true;
    final generation = ++_autoPingGeneration;
    var nextIndex = 0;
    Future<void> worker() async {
      while (true) {
        if (!mounted ||
            generation != _autoPingGeneration ||
            _pingAllRunning ||
            nextIndex >= targets.length) {
          return;
        }
        final address = targets[nextIndex++].primaryAddress!.trim();
        try {
          final result = await ref
              .read(tailnetControllerProvider.notifier)
              .ping(address)
              .timeout(_autoPingTimeout);
          if (!mounted ||
              generation != _autoPingGeneration ||
              _pingAllRunning ||
              _pings[address] is _PingPending) {
            continue;
          }
          setState(() => _pings[address] = _PingSuccess(result));
        } catch (_) {
          if (!mounted ||
              generation != _autoPingGeneration ||
              _pingAllRunning ||
              _pings[address] is _PingPending) {
            continue;
          }
          if (_pings.containsKey(address)) {
            setState(() => _pings.remove(address));
          }
        }
      }
    }

    try {
      final workerCount = math.min(_autoPingConcurrency, targets.length);
      await Future.wait([
        for (var index = 0; index < workerCount; index++) worker(),
      ]);
    } finally {
      _autoPingRunning = false;
    }
  }

  Future<void> _setExitNode(String value, String busyKey) async {
    if (_exitBusy.contains(busyKey)) {
      return;
    }
    final unlocked = await ensureAdminUnlocked(context, ref);
    if (!unlocked || !mounted) {
      return;
    }
    setState(() {
      _exitBusy.add(busyKey);
      _actionError = null;
    });
    try {
      await ref.read(tailnetControllerProvider.notifier).setExitNode(value);
      if (mounted) {
        BannerHost.maybeOf(context)?.show(
          value.isEmpty ? '已清除出口节点' : '已设置出口节点：$value',
          level: BannerLevel.success,
        );
      }
    } catch (error) {
      if (mounted) {
        setState(() => _actionError = errorTextOf(error));
      }
    } finally {
      if (mounted) {
        setState(() => _exitBusy.remove(busyKey));
      }
    }
  }

  Future<void> _applyManualExitNode() async {
    if (_exitBusy.isNotEmpty) {
      return;
    }
    final value = _manualExitNode.text.trim();
    if (value.isEmpty) {
      setState(() => _manualExitNodeError = '请输入出口节点，或点击清除');
      return;
    }
    final error = validateExitNode(value);
    if (error != null) {
      setState(() => _manualExitNodeError = error);
      return;
    }
    setState(() => _manualExitNodeError = null);
    await _setExitNode(value, 'manual');
  }

  Future<void> _pickExitNode(List<Peer> exitNodeOptions, String current) async {
    if (_exitBusy.isNotEmpty) {
      return;
    }
    final options = <PickerOption>[
      const PickerOption(
        value: '',
        title: '不使用出口节点',
        subtitle: '公网流量不经过其他设备',
        key: Key('exit-option-none'),
      ),
      for (final peer in exitNodeOptions)
        if (_peerSelectorValue(peer).isNotEmpty)
          PickerOption(
            value: _peerSelectorValue(peer),
            title: _peerSelectorValue(peer),
            subtitle: _exitNodeOptionSubtitle(peer),
            trailingLabel: peer.online ? '在线' : '离线',
            key: Key('exit-option-${_peerSelectorValue(peer)}'),
            selectedKey: Key(
              'exit-option-selected-${_peerSelectorValue(peer)}',
            ),
          ),
    ];
    final selected = await showOptionPickerDialog(
      context: context,
      title: '选择出口节点',
      subtitle: '仅列出允许作为出口节点的设备；也可在下方手动输入 IP、主机名或 auto:<expr>。',
      selectedValue: current,
      options: options,
    );
    if (!mounted || selected == null || selected == current) {
      return;
    }
    await _setExitNode(selected, 'dropdown');
  }

  static String _peerSelectorValue(Peer peer) {
    final hostname = peer.hostname.trim();
    if (hostname.isNotEmpty) {
      return hostname;
    }
    return peer.primaryAddress ?? peer.id.trim();
  }

  static String _exitNodeOptionSubtitle(Peer peer) {
    final parts = <String>[
      if (!peer.online) '离线',
      if (peer.addresses.isNotEmpty) peer.addresses.join(', '),
    ];
    return parts.isEmpty ? '允许作为出口节点' : parts.join(' · ');
  }

  @override
  Widget build(BuildContext context) {
    final state = ref.watch(tailnetControllerProvider);
    final status = state.status;
    final scheme = context.colorScheme;
    final peers = status?.peers ?? const <Peer>[];
    final online = peers.where((peer) => peer.online).toList(growable: false);
    final offline = peers.where((peer) => !peer.online).toList(growable: false);
    final exitNodeOptions = status?.exitNodeOptions ?? const <Peer>[];
    final exitNode =
        (status?.effectiveExitNode ?? state.settings?.config.exitNode ?? '')
            .trim();
    final hasPingTargets = online.any(
      (peer) => (peer.primaryAddress ?? '').isNotEmpty,
    );

    return SingleChildScrollView(
      key: const Key('devices-page'),
      padding: pagePadding,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          PageHeader(
            title: '设备',
            subtitle: 'tailnet 中的设备、延迟与出口节点',
            trailing: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (_pingAllRunning)
                  OutlinedButton.icon(
                    key: const Key('devices-cancel-ping-all'),
                    onPressed: _cancelPingAll,
                    icon: GlyphIcon(
                      AppGlyphs.close,
                      size: 16,
                      color: scheme.primary,
                    ),
                    label: Text('取消 $_pingAllCompleted/$_pingAllTotal'),
                  )
                else
                  FilledButton.icon(
                    key: const Key('devices-ping-all'),
                    onPressed: hasPingTargets
                        ? () => unawaited(_startPingAll(online))
                        : null,
                    icon: GlyphIcon(
                      AppGlyphs.status,
                      size: 16,
                      color: scheme.onPrimary,
                    ),
                    label: const Text('全部测速'),
                  ),
                const SizedBox(width: 8),
                if (_refreshing)
                  Padding(
                    padding: const EdgeInsets.all(7),
                    child: ActivityIndicator(size: 18, color: scheme.primary),
                  )
                else
                  ActionIconButton(
                    key: const Key('devices-refresh'),
                    glyph: AppGlyphs.refresh,
                    tooltip: '刷新设备状态',
                    onPressed: () => unawaited(_refreshStatus()),
                  ),
              ],
            ),
          ),
          if (_pingAllSummary != null)
            Padding(
              padding: const EdgeInsets.only(top: 8),
              child: Text(
                _pingAllSummary!,
                key: const Key('devices-ping-all-summary'),
                style: AppTextStyle.caption1
                    .of(context, emphasized: true)
                    .copyWith(color: scheme.onSurfaceVariant),
              ),
            ),
          if (_actionError != null)
            Padding(
              padding: const EdgeInsets.only(top: 12),
              child: NoticeBanner(
                key: const Key('devices-error-banner'),
                level: NoticeLevel.error,
                message: _actionError!,
              ),
            ),
          Padding(
            padding: const EdgeInsets.only(top: 12),
            child: _ExitNodeCard(
              exitNode: exitNode,
              busy: _exitBusy.isNotEmpty,
              onOpenPicker: () => _pickExitNode(exitNodeOptions, exitNode),
              onClear: () => _setExitNode('', ''),
              manualController: _manualExitNode,
              manualError: _manualExitNodeError,
              onManualChanged: (_) {
                if (_manualExitNodeError != null) {
                  setState(() => _manualExitNodeError = null);
                }
              },
              onManualApply: () => unawaited(_applyManualExitNode()),
            ),
          ),
          if (status == null)
            generateSection(
              title: '设备',
              last: true,
              items: const [
                DecorationListItem(
                  leading: GlyphIcon(AppGlyphs.devices),
                  title: Text('正在获取设备列表…'),
                ),
              ],
            )
          else if (peers.isEmpty)
            generateSection(
              title: '设备',
              last: true,
              items: [
                DecorationListItem(
                  leading: GlyphIcon(
                    AppGlyphs.devices,
                    color: scheme.onSurfaceVariant,
                  ),
                  title: const Text('暂无设备', key: Key('devices-empty')),
                  subtitle: const Text('登录并连接 tailnet 后，其他设备会显示在这里。'),
                ),
              ],
            )
          else ...[
            KeyedSubtree(
              key: const Key('online-peers'),
              child: generateSection(
                title: '在线设备',
                items: online.isEmpty
                    ? [
                        DecorationListItem(
                          leading: GlyphIcon(
                            AppGlyphs.devices,
                            color: scheme.onSurfaceVariant,
                          ),
                          title: const Text('暂无在线设备'),
                          subtitle: const Text('当前 tailnet 中没有在线设备。'),
                        ),
                      ]
                    : [
                        for (final peer in online)
                          _buildPeerItem(context, peer, exitNode),
                      ],
              ),
            ),
            if (offline.isNotEmpty)
              KeyedSubtree(
                key: const Key('offline-peers'),
                child: generateSection(
                  title: '离线设备',
                  last: true,
                  items: [
                    for (final peer in offline)
                      _buildPeerItem(context, peer, exitNode),
                  ],
                ),
              ),
          ],
        ],
      ),
    );
  }

  Widget _buildPeerItem(BuildContext context, Peer peer, String exitNode) {
    final scheme = context.colorScheme;
    final address = peer.primaryAddress;
    final isExit = isCurrentExitNode(peer, exitNode);
    final hostname = peer.hostname.trim();
    final displayName = hostname.isEmpty ? '未知设备' : hostname;
    final keyName = hostname.isNotEmpty ? hostname : (address ?? 'unknown');
    final os = osLabel(peer.os);
    final pingState = address == null ? null : _pings[address];
    final pingResult = pingState is _PingSuccess ? pingState.result : null;
    final connectionText = formatPeerConnection(peer, ping: pingResult);
    final directConnection = pingResult?.direct ?? peer.direct;
    final relayConnection =
        !directConnection &&
        (peer.hasRelay || (pingResult != null && !pingResult.direct));
    final connectionColor = !peer.online
        ? scheme.onSurfaceVariant
        : directConnection
        ? scheme.success
        : relayConnection
        ? scheme.warning
        : scheme.onSurfaceVariant;
    final connectionKey = address == null
        ? null
        : peer.online
        ? Key('peer-connection-$address')
        : Key('peer-offline-$address');
    final exitBusy = _exitBusy.contains(keyName);
    final exitValue = hostname.isNotEmpty ? hostname : (address ?? '');
    final pingPending = peer.online && pingState is _PingPending;

    final title = Row(
      children: [
        Flexible(
          child: Text(
            displayName,
            key: Key('peer-name-$keyName'),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
        ),
        if (os.isNotEmpty) ...[
          const SizedBox(width: 6),
          Text(
            '·',
            style: AppTextStyle.footnote
                .of(context)
                .copyWith(color: scheme.onSurfaceVariant),
          ),
          const SizedBox(width: 6),
          Text(
            os,
            style: AppTextStyle.footnote
                .of(context)
                .copyWith(color: scheme.onSurfaceVariant),
          ),
        ],
      ],
    );

    final connectionRow = Row(
      children: [
        Expanded(
          child: Text(
            connectionText,
            key: connectionKey,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: AppTextStyle.caption1
                .of(context, emphasized: true)
                .copyWith(color: connectionColor),
          ),
        ),
        if (pingPending) ...[
          const SizedBox(width: 6),
          ActivityIndicator(size: 12, color: scheme.primary),
          const SizedBox(width: 4),
          Text(
            '测速中…',
            key: address == null ? null : Key('peer-ping-pending-$address'),
            maxLines: 1,
            style: AppTextStyle.caption1
                .of(context)
                .copyWith(color: scheme.onSurfaceVariant),
          ),
        ],
        if (isExit) ...[
          const SizedBox(width: 8),
          StatusBadge(
            label: '当前出口节点',
            color: scheme.primary,
            glyph: AppGlyphs.shuffle,
          ),
        ],
      ],
    );

    final subtitle = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      children: [
        connectionRow,
        if (peer.online && pingState is _PingFailure)
          Padding(
            padding: const EdgeInsets.only(top: 4),
            child: Text(
              '测速失败：${pingState.message}',
              key: address == null ? null : Key('peer-ping-error-$address'),
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: AppTextStyle.caption1
                  .of(context)
                  .copyWith(color: scheme.error),
            ),
          ),
        if (peer.addresses.isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(top: 4),
            child: Wrap(
              spacing: 12,
              runSpacing: 4,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                for (final item in peer.addresses)
                  Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Flexible(
                        child: Text(
                          item,
                          key: Key('peer-address-$item'),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: AppTextStyle.footnote
                              .of(context)
                              .copyWith(
                                color: scheme.onSurfaceVariant,
                                fontFeatures: const [
                                  FontFeature.tabularFigures(),
                                ],
                              ),
                        ),
                      ),
                      const SizedBox(width: 2),
                      CopyButton(
                        key: Key('peer-copy-$item'),
                        text: item,
                        tooltip: '复制地址',
                        message: '已复制地址',
                        iconSize: 13,
                      ),
                    ],
                  ),
              ],
            ),
          ),
        if (peer.hasTraffic || peer.lastSeen.trim().isNotEmpty)
          Padding(
            padding: const EdgeInsets.only(top: 4),
            child: Wrap(
              spacing: 10,
              runSpacing: 2,
              children: [
                if (peer.hasTraffic)
                  Text(
                    '↓ ${formatBytes(peer.rxBytes)} · ↑ ${formatBytes(peer.txBytes)}',
                    key: Key('peer-traffic-$keyName'),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: AppTextStyle.caption2
                        .of(context)
                        .copyWith(color: scheme.onSurfaceVariant),
                  ),
                if (peer.lastSeen.trim().isNotEmpty)
                  Text(
                    '最近活动：${formatLastSeen(peer.lastSeen)}',
                    key: Key('peer-last-seen-$keyName'),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: AppTextStyle.caption2
                        .of(context)
                        .copyWith(color: scheme.onSurfaceVariant),
                  ),
              ],
            ),
          ),
      ],
    );

    Widget? trailing;
    if (peer.online) {
      trailing = Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (address != null && address.isNotEmpty)
            IgnorePointer(
              ignoring: _pingAllRunning || pingState is _PingPending,
              child: TextButton(
                key: Key('peer-ping-$address'),
                onPressed: () => _ping(peer),
                style: ButtonStyle(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 8,
                    vertical: 4,
                  ),
                  minimumSize: const Size(0, 28),
                  tapTargetSize: TapTargetSize.shrinkWrap,
                  foregroundColor: WidgetStatePropertyAll(
                    _pingAllRunning || pingState is _PingPending
                        ? scheme.primary.withValues(alpha: 0.4)
                        : scheme.primary,
                  ),
                  textStyle: AppTextStyle.caption1.of(
                    context,
                    emphasized: true,
                  ),
                ),
                child: Text(pingState == null ? '测延迟' : '重测'),
              ),
            ),
          if (peer.exitNodeOption) ...[
            const SizedBox(width: 2),
            IgnorePointer(
              ignoring: exitBusy,
              child: TextButton(
                key: Key('peer-exit-$keyName'),
                onPressed: () => _setExitNode(isExit ? '' : exitValue, keyName),
                style: ButtonStyle(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 8,
                    vertical: 4,
                  ),
                  minimumSize: const Size(0, 28),
                  tapTargetSize: TapTargetSize.shrinkWrap,
                  foregroundColor: WidgetStatePropertyAll(
                    exitBusy
                        ? scheme.onSurfaceVariant.withValues(alpha: 0.4)
                        : (isExit ? scheme.error : scheme.primary),
                  ),
                  textStyle: AppTextStyle.caption1.of(
                    context,
                    emphasized: true,
                  ),
                ),
                child: Text(isExit ? '取消出口' : '设为出口'),
              ),
            ),
          ],
        ],
      );
    }

    return DecorationListItem(
      key: Key('peer-$keyName'),
      isSelected: isExit,
      leading: GlyphIcon(
        AppGlyphs.devices,
        color: peer.online ? scheme.success : scheme.onSurfaceVariant,
      ),
      title: title,
      subtitle: subtitle,
      trailing: trailing,
    );
  }
}

class _ExitNodeCard extends StatelessWidget {
  const _ExitNodeCard({
    required this.exitNode,
    required this.busy,
    required this.onOpenPicker,
    required this.onClear,
    required this.manualController,
    required this.manualError,
    required this.onManualChanged,
    required this.onManualApply,
  });

  final String exitNode;
  final bool busy;
  final VoidCallback onOpenPicker;
  final VoidCallback onClear;
  final TextEditingController manualController;
  final String? manualError;
  final ValueChanged<String> onManualChanged;
  final VoidCallback onManualApply;

  @override
  Widget build(BuildContext context) {
    final scheme = context.colorScheme;
    return Card(
      inert: true,
      padding: const EdgeInsets.all(16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          Row(
            children: [
              Container(
                width: 40,
                height: 40,
                alignment: Alignment.center,
                decoration: ShapeDecoration(
                  color: scheme.primary.withValues(alpha: 0.14),
                  shape: AppShape.all(12),
                ),
                child: GlyphIcon(
                  AppGlyphs.shuffle,
                  color: scheme.primary,
                  size: 20,
                ),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(
                      '当前出口节点',
                      style: AppTextStyle.footnote
                          .of(context)
                          .copyWith(color: scheme.onSurfaceVariant),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      exitNode.isEmpty ? '未设置' : exitNode,
                      key: const Key('exit-node-current'),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: AppTextStyle.subheadline
                          .of(context, emphasized: true)
                          .copyWith(color: scheme.onSurface),
                    ),
                  ],
                ),
              ),
              if (exitNode.isNotEmpty)
                IgnorePointer(
                  ignoring: busy,
                  child: Opacity(
                    opacity: busy ? 0.5 : 1,
                    child: TextButton(
                      key: const Key('exit-node-clear'),
                      onPressed: onClear,
                      child: const Text('清除'),
                    ),
                  ),
                ),
            ],
          ),
          const SizedBox(height: 12),
          IgnorePointer(
            ignoring: busy,
            child: Opacity(
              opacity: busy ? 0.6 : 1,
              child: OutlinedButton(
                key: const Key('exit-node-dropdown'),
                onPressed: onOpenPicker,
                style: ButtonStyle(
                  minimumSize: const Size.fromHeight(44),
                  padding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 8,
                  ),
                ),
                child: Row(
                  children: [
                    Expanded(
                      child: Text(
                        exitNode.isEmpty ? '选择出口节点…' : exitNode,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        textAlign: TextAlign.left,
                      ),
                    ),
                    const SizedBox(width: 8),
                    GlyphIcon(
                      AppGlyphs.chevronDown,
                      size: 16,
                      color: scheme.onSurfaceVariant,
                    ),
                  ],
                ),
              ),
            ),
          ),
          const SizedBox(height: 10),
          Text(
            '手动输入兜底（支持 auto:<expr>）',
            style: AppTextStyle.caption1
                .of(context)
                .copyWith(color: scheme.onSurfaceVariant),
          ),
          const SizedBox(height: 4),
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                child: TextField(
                  key: const Key('exit-node-manual-field'),
                  controller: manualController,
                  enabled: !busy,
                  decoration: const InputDecoration(
                    hintText: 'IP、主机名或 auto:any',
                  ),
                  onChanged: onManualChanged,
                  onSubmitted: (_) => onManualApply(),
                ),
              ),
              const SizedBox(width: 8),
              IgnorePointer(
                ignoring: busy,
                child: Opacity(
                  opacity: busy ? 0.5 : 1,
                  child: FilledButton(
                    key: const Key('exit-node-manual-apply'),
                    onPressed: onManualApply,
                    child: const Text('应用'),
                  ),
                ),
              ),
            ],
          ),
          if (manualError != null)
            Padding(
              padding: const EdgeInsets.only(top: 4),
              child: Text(
                manualError!,
                key: const Key('exit-node-manual-error'),
                style: AppTextStyle.caption1
                    .of(context)
                    .copyWith(color: scheme.error),
              ),
            ),
        ],
      ),
    );
  }
}
