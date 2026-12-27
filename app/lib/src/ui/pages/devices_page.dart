import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:prism_ui/icons/icons.dart';
import 'package:prism_ui/prism_ui.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/tailnet_controller.dart';
import 'package:tailnet/src/ui/glyphs.dart';
import 'package:tailnet/src/ui/widgets/common.dart';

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
  final Map<String, _PingState> _pings = {};
  final Set<String> _exitBusy = {};
  String? _actionError;

  Future<void> _ping(Peer peer) async {
    final address = peer.primaryAddress;
    if (address == null || address.isEmpty || _pings[address] is _PingPending) {
      return;
    }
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

  Future<void> _setExitNode(String value, String busyKey) async {
    if (_exitBusy.contains(busyKey)) {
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

  static bool _isCurrentExitNode(Peer peer, String exitNode) {
    final target = exitNode.trim().toLowerCase();
    if (target.isEmpty) {
      return false;
    }
    final hostname = peer.hostname.trim().toLowerCase();
    if (hostname.isNotEmpty) {
      if (hostname == target || target.startsWith('$hostname.')) {
        return true;
      }
    }
    return peer.addresses.any((address) => address.toLowerCase() == target);
  }

  @override
  Widget build(BuildContext context) {
    final state = ref.watch(tailnetControllerProvider);
    final status = state.status;
    final scheme = context.colorScheme;
    final peers = status?.peers ?? const <Peer>[];
    final online = peers.where((peer) => peer.online).toList(growable: false);
    final offline = peers.where((peer) => !peer.online).toList(growable: false);
    final exitNode =
        (status?.config.exitNode ?? state.settings?.config.exitNode ?? '')
            .trim();

    return SingleChildScrollView(
      key: const Key('devices-page'),
      padding: const EdgeInsets.only(bottom: 28),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          PageHeader(
            title: '设备',
            subtitle: 'tailnet 中的设备、延迟与出口节点',
            trailing: ActionIconButton(
              key: const Key('devices-refresh'),
              glyph: AppGlyphs.refresh,
              tooltip: '刷新设备状态',
              onPressed: () {
                ref
                    .read(tailnetControllerProvider.notifier)
                    .refreshStatus()
                    .catchError((Object error) {
                      if (mounted) {
                        setState(() => _actionError = errorTextOf(error));
                      }
                    });
              },
            ),
          ),
          if (_actionError != null)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
              child: NoticeBanner(
                key: const Key('devices-error-banner'),
                level: NoticeLevel.error,
                message: _actionError!,
              ),
            ),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
            child: _ExitNodeCard(
              exitNode: exitNode,
              busy: _exitBusy.contains(''),
              onClear: () => _setExitNode('', ''),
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
    final isExit = _isCurrentExitNode(peer, exitNode);
    final hostname = peer.hostname.trim();
    final displayName = hostname.isEmpty ? '未知设备' : hostname;
    final keyName = hostname.isNotEmpty ? hostname : (address ?? 'unknown');
    final os = osLabel(peer.os);
    final pingState = address == null ? null : _pings[address];
    final relay = peer.relayLabel;
    final connectionText = peer.direct
        ? '直连'
        : relay.isNotEmpty
        ? '中继 · $relay'
        : (peer.active ? '在线 · 活跃' : '在线');
    final connectionColor = peer.direct
        ? scheme.success
        : relay.isNotEmpty
        ? scheme.warning
        : scheme.onSurfaceVariant;
    final exitBusy = _exitBusy.contains(keyName);
    final exitValue = hostname.isNotEmpty ? hostname : (address ?? '');

    final subtitle = Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      children: [
        if (os.isNotEmpty) Text(os),
        if (peer.online)
          Padding(
            padding: const EdgeInsets.only(top: 4),
            child: Text(
              connectionText,
              key: address == null ? null : Key('peer-connection-$address'),
              style: AppTextStyle.caption1
                  .of(context, emphasized: true)
                  .copyWith(color: connectionColor),
            ),
          ),
        if (isExit)
          Padding(
            padding: const EdgeInsets.only(top: 4),
            child: StatusBadge(
              label: '当前出口节点',
              color: scheme.primary,
              glyph: AppGlyphs.shuffle,
            ),
          ),
        for (final item in peer.addresses)
          Padding(
            padding: const EdgeInsets.only(top: 2),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                Flexible(
                  child: Text(
                    item,
                    key: Key('peer-address-$item'),
                    overflow: TextOverflow.ellipsis,
                    style: AppTextStyle.footnote
                        .of(context)
                        .copyWith(
                          color: scheme.onSurfaceVariant,
                          fontFeatures: const [FontFeature.tabularFigures()],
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
          ),
        if (pingState is _PingPending)
          Padding(
            padding: const EdgeInsets.only(top: 4),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                ActivityIndicator(size: 12, color: scheme.primary),
                const SizedBox(width: 5),
                Text(
                  '测速中…',
                  key: address == null
                      ? null
                      : Key('peer-ping-pending-$address'),
                  style: AppTextStyle.caption1
                      .of(context)
                      .copyWith(color: scheme.onSurfaceVariant),
                ),
              ],
            ),
          )
        else if (pingState is _PingSuccess)
          Padding(
            padding: const EdgeInsets.only(top: 4),
            child: Text(
              formatPingResult(pingState.result, peer: peer),
              key: address == null ? null : Key('peer-ping-result-$address'),
              style: AppTextStyle.caption1
                  .of(context, emphasized: true)
                  .copyWith(
                    color: pingState.result.direct
                        ? scheme.success
                        : scheme.warning,
                  ),
            ),
          )
        else if (pingState is _PingFailure)
          Padding(
            padding: const EdgeInsets.only(top: 4),
            child: Text(
              '测速失败：${pingState.message}',
              key: address == null ? null : Key('peer-ping-error-$address'),
              style: AppTextStyle.caption1
                  .of(context)
                  .copyWith(color: scheme.error),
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
            TextButton(
              key: Key('peer-ping-$address'),
              onPressed: () => _ping(peer),
              style: ButtonStyle(
                padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                minimumSize: const Size(0, 28),
                tapTargetSize: TapTargetSize.shrinkWrap,
                foregroundColor: WidgetStatePropertyAll(
                  pingState is _PingPending
                      ? scheme.primary.withValues(alpha: 0.4)
                      : scheme.primary,
                ),
                textStyle: AppTextStyle.caption1.of(context, emphasized: true),
              ),
              child: Text(pingState == null ? '测延迟' : '重测'),
            ),
          const SizedBox(width: 2),
          TextButton(
            key: Key('peer-exit-$keyName'),
            onPressed: () => _setExitNode(isExit ? '' : exitValue, keyName),
            style: ButtonStyle(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
              minimumSize: const Size(0, 28),
              tapTargetSize: TapTargetSize.shrinkWrap,
              foregroundColor: WidgetStatePropertyAll(
                exitBusy
                    ? scheme.onSurfaceVariant.withValues(alpha: 0.4)
                    : (isExit ? scheme.error : scheme.primary),
              ),
              textStyle: AppTextStyle.caption1.of(context, emphasized: true),
            ),
            child: Text(isExit ? '取消出口' : '设为出口'),
          ),
        ],
      );
    } else {
      trailing = Text(
        '离线',
        key: address == null ? null : Key('peer-offline-$address'),
        style: AppTextStyle.caption1
            .of(context, emphasized: true)
            .copyWith(color: scheme.onSurfaceVariant),
      );
    }

    return DecorationListItem(
      key: Key('peer-$keyName'),
      isSelected: isExit,
      leading: GlyphIcon(
        AppGlyphs.devices,
        color: peer.online ? scheme.success : scheme.onSurfaceVariant,
      ),
      title: Text(
        displayName,
        key: Key('peer-name-$keyName'),
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
      ),
      subtitle: subtitle,
      trailing: trailing,
    );
  }
}

class _ExitNodeCard extends StatelessWidget {
  const _ExitNodeCard({
    required this.exitNode,
    required this.busy,
    required this.onClear,
  });

  final String exitNode;
  final bool busy;
  final VoidCallback onClear;

  @override
  Widget build(BuildContext context) {
    final scheme = context.colorScheme;
    return Card(
      inert: true,
      padding: const EdgeInsets.all(16),
      child: Row(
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
            TextButton(
              key: const Key('exit-node-clear'),
              onPressed: onClear,
              child: Text(busy ? '清除中…' : '清除'),
            ),
        ],
      ),
    );
  }
}
