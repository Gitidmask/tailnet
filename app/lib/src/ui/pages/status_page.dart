import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:prism_ui/icons/icons.dart';
import 'package:prism_ui/prism_ui.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/app_state.dart';
import 'package:tailnet/src/state/preferences_controller.dart';
import 'package:tailnet/src/state/providers.dart';
import 'package:tailnet/src/state/tailnet_controller.dart';
import 'package:tailnet/src/ui/glyphs.dart';
import 'package:tailnet/src/ui/widgets/common.dart';

class StatusPage extends ConsumerStatefulWidget {
  const StatusPage({super.key});

  @override
  ConsumerState<StatusPage> createState() => _StatusPageState();
}

class _StatusPageState extends ConsumerState<StatusPage> {
  bool _busy = false;
  bool _autoOpenBusy = false;
  String? _actionError;

  Future<void> _setAutoOpenAuthUrl(bool value) async {
    if (_autoOpenBusy) {
      return;
    }
    setState(() {
      _autoOpenBusy = true;
      _actionError = null;
    });
    try {
      await ref.read(preferencesProvider.notifier).setAutoOpenAuthUrl(value);
    } catch (error) {
      if (mounted) {
        setState(() => _actionError = '保存自动打开设置失败：${errorTextOf(error)}');
      }
    } finally {
      if (mounted) {
        setState(() => _autoOpenBusy = false);
      }
    }
  }

  Future<void> _run(Future<void> Function() action) async {
    if (_busy) {
      return;
    }
    setState(() {
      _busy = true;
      _actionError = null;
    });
    try {
      await action();
    } catch (error) {
      if (!mounted) {
        return;
      }
      setState(() => _actionError = errorTextOf(error));
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  Future<void> _confirmLogout() async {
    final confirmed = await showFloatingDialog<bool>(
      context: context,
      child: Builder(
        builder: (dialogContext) {
          return AlertDialog(
            title: '退出登录',
            destructive: true,
            actions: [
              TextButton(
                key: const Key('logout-cancel'),
                onPressed: () => Navigator.of(dialogContext).pop(false),
                child: const Text('取消'),
              ),
              TextButton(
                key: const Key('logout-confirm'),
                onPressed: () => Navigator.of(dialogContext).pop(true),
                child: const Text('退出登录'),
              ),
            ],
            child: const Text('退出登录会清除已保存的授权密钥，下次启动需要重新登录。'),
          );
        },
      ),
    );
    if (confirmed != true || !mounted) {
      return;
    }
    await _run(() => ref.read(tailnetControllerProvider.notifier).logout());
  }

  Future<void> _openUrl(String url) async {
    final uri = Uri.tryParse(url.trim());
    if (uri == null) {
      if (mounted) {
        setState(() => _actionError = '登录地址无效：$url');
      }
      return;
    }
    try {
      final opened = await ref.read(urlOpenerProvider)(uri);
      if (!opened && mounted) {
        setState(() => _actionError = '无法打开登录地址：$url');
      }
    } catch (error) {
      if (mounted) {
        setState(() => _actionError = '无法打开登录地址：${errorTextOf(error)}');
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final state = ref.watch(tailnetControllerProvider);
    final preferences = ref.watch(preferencesProvider);
    final status = state.status;
    final config = status?.config ?? state.settings?.config;
    final scheme = context.colorScheme;
    final authUrl = status?.authUrl.trim() ?? '';
    final coreState = status?.state ?? CoreState.unknown;
    final routes = status?.routes ?? const <String>[];
    final health = status?.health ?? const <String>[];
    final coreHealth = state.health;
    final healthError = state.healthError?.trim() ?? '';
    final healthSummary = buildHealthSummary(
      status: status,
      health: coreHealth,
    );
    final exitNode = status?.effectiveExitNode ?? '';
    final interfaceName = config?.interfaceName.trim() ?? '';
    final addresses = status?.addresses ?? const <String>[];
    final magicDnsSuffix = status?.magicDnsSuffix.trim() ?? '';
    final controlUrl = config?.controlUrl.trim() ?? '';
    final hostname = (status?.hostname.trim().isNotEmpty ?? false)
        ? status!.hostname.trim()
        : (config?.hostname.trim() ?? '');
    final proxyAddress = (status?.proxy.address.trim().isNotEmpty ?? false)
        ? status!.proxy.address.trim()
        : (config?.listenAddr.trim() ?? '');
    final proxyListening = status?.proxy.listening ?? false;
    final interfaceAvailable = status?.interface.available ?? false;
    final protocols = status?.proxy.protocols ?? const <String>[];

    return SingleChildScrollView(
      key: const Key('status-page'),
      padding: const EdgeInsets.only(bottom: 28),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          PageHeader(
            title: '状态',
            subtitle: 'Tailscale 连接与本地代理',
            trailing: ActionIconButton(
              key: const Key('status-refresh'),
              glyph: AppGlyphs.refresh,
              tooltip: '刷新状态',
              onPressed: () => _run(
                () => ref
                    .read(tailnetControllerProvider.notifier)
                    .refreshStatus(),
              ),
            ),
          ),
          if (!state.hasInterface && state.isReady)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
              child: NoticeBanner(
                key: const Key('status-onboarding'),
                level: NoticeLevel.warning,
                title: '尚未选择网卡',
                message: 'tailnet 需要绑定一个网络接口才能建立代理连接。请前往设置选择网卡。',
                action: FilledButton(
                  key: const Key('status-go-settings'),
                  onPressed: () => ref
                      .read(navigationProvider.notifier)
                      .select(AppSection.settings),
                  child: const Text('去设置'),
                ),
              ),
            ),
          if (_actionError != null)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
              child: NoticeBanner(
                key: const Key('status-action-error'),
                level: NoticeLevel.error,
                message: _actionError!,
              ),
            ),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
            child: _StatusOverviewCard(
              state: state,
              busy: _busy,
              onLogin: () => _run(
                () => ref.read(tailnetControllerProvider.notifier).login(),
              ),
              onLogout: _confirmLogout,
              onChooseInterface: () => ref
                  .read(navigationProvider.notifier)
                  .select(AppSection.settings),
            ),
          ),
          if (coreState == CoreState.needsApproval)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
              child: NoticeBanner(
                key: const Key('status-approval-guidance'),
                level: NoticeLevel.warning,
                title: '需要管理员批准',
                message: '请在 Tailscale 管理控制台批准此设备，批准后会自动连接，无需重复登录。',
              ),
            ),
          if (authUrl.isNotEmpty &&
              coreState != CoreState.running &&
              coreState != CoreState.failed &&
              coreState != CoreState.stopped)
            generateSection(
              title: '登录',
              items: [
                DecorationListItem(
                  leading: GlyphIcon(AppGlyphs.link, color: scheme.primary),
                  title: const Text('登录地址'),
                  subtitle: Semantics(
                    link: true,
                    label: '打开登录地址',
                    child: MouseRegion(
                      cursor: SystemMouseCursors.click,
                      child: GestureDetector(
                        behavior: HitTestBehavior.opaque,
                        onTap: () => _openUrl(authUrl),
                        child: Text(
                          authUrl,
                          key: const Key('status-auth-url'),
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: AppTextStyle.footnote
                              .of(context)
                              .copyWith(
                                color: scheme.primary,
                                decoration: TextDecoration.underline,
                              ),
                        ),
                      ),
                    ),
                  ),
                  trailing: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      CopyButton(
                        key: const Key('status-copy-auth-url'),
                        text: authUrl,
                        tooltip: '复制登录地址',
                        message: '已复制登录地址',
                        iconSize: 15,
                      ),
                      const SizedBox(width: 4),
                      ActionIconButton(
                        key: const Key('status-open-auth-url'),
                        glyph: AppGlyphs.openExternal,
                        tooltip: '打开登录地址',
                        onPressed: () => _openUrl(authUrl),
                      ),
                    ],
                  ),
                ),
                DecorationListItem(
                  leading: GlyphIcon(
                    AppGlyphs.openExternal,
                    color: scheme.onSurfaceVariant,
                  ),
                  title: const Text('新登录链接自动打开'),
                  subtitle: const Text('同一登录地址只自动打开一次，可随时关闭'),
                  trailing: _autoOpenBusy
                      ? Padding(
                          padding: const EdgeInsets.symmetric(horizontal: 12),
                          child: ActivityIndicator(
                            size: 16,
                            color: scheme.primary,
                          ),
                        )
                      : Switch(
                          key: const Key('status-auto-open-auth'),
                          value: preferences.autoOpenAuthUrl,
                          onChanged: _setAutoOpenAuthUrl,
                        ),
                ),
              ],
            ),
          generateSection(
            title: '本机',
            items: [
              DecorationListItem(
                leading: GlyphIcon(AppGlyphs.tailscale, color: scheme.primary),
                title: const Text('Tailscale 地址'),
                subtitle: Text(
                  addresses.isEmpty ? '尚未分配地址' : addresses.join('\n'),
                  key: const Key('status-addresses'),
                  style: AppTextStyle.footnote
                      .of(context)
                      .copyWith(
                        color: scheme.onSurfaceVariant,
                        fontFeatures: const [FontFeature.tabularFigures()],
                      ),
                ),
                trailing: addresses.isEmpty
                    ? null
                    : CopyButton(
                        key: const Key('status-copy-addresses'),
                        text: addresses.join(', '),
                        tooltip: '复制本机地址',
                        message: '已复制本机地址',
                      ),
              ),
              DecorationListItem(
                leading: GlyphIcon(
                  AppGlyphs.dns,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('MagicDNS 后缀'),
                subtitle: Text(
                  magicDnsSuffix.isEmpty ? '—' : magicDnsSuffix,
                  key: const Key('status-magicdns'),
                ),
              ),
              DecorationListItem(
                leading: GlyphIcon(
                  AppGlyphs.wifi,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('选定网卡'),
                subtitle: Text(
                  interfaceName.isEmpty ? '未选择网卡' : interfaceName,
                  key: const Key('status-interface'),
                ),
                trailing: interfaceName.isEmpty
                    ? null
                    : StatusBadge(
                        label: interfaceAvailable ? '可用' : '不可用',
                        color: interfaceAvailable
                            ? scheme.success
                            : scheme.error,
                      ),
              ),
              DecorationListItem(
                leading: GlyphIcon(
                  AppGlyphs.shuffle,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('出口节点'),
                subtitle: Text(
                  exitNode.isEmpty ? '未使用' : exitNode,
                  key: const Key('status-exit-node'),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
              ),
              DecorationListItem(
                leading: GlyphIcon(
                  AppGlyphs.shuffle,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('监听代理地址'),
                subtitle: Text(
                  proxyAddress.isEmpty ? '—' : proxyAddress,
                  key: const Key('status-proxy'),
                ),
                trailing: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    StatusBadge(
                      label: proxyListening ? '监听中' : '未监听',
                      color: proxyListening
                          ? scheme.success
                          : scheme.onSurfaceVariant,
                    ),
                    if (proxyAddress.isNotEmpty) ...[
                      const SizedBox(width: 4),
                      CopyButton(
                        text: proxyAddress,
                        tooltip: '复制代理地址',
                        message: '已复制代理地址',
                      ),
                    ],
                  ],
                ),
              ),
              DecorationListItem(
                leading: GlyphIcon(
                  AppGlyphs.link,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('控制服务器'),
                subtitle: Text(
                  controlUrl.isEmpty ? 'Tailscale 默认控制面' : controlUrl,
                  key: const Key('status-control-url'),
                ),
              ),
              DecorationListItem(
                leading: GlyphIcon(
                  AppGlyphs.shuffle,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('代理协议'),
                subtitle: Text(
                  protocols.isEmpty ? '—' : protocols.join(' / '),
                  key: const Key('status-proxy-protocols'),
                ),
              ),
              DecorationListItem(
                leading: GlyphIcon(
                  AppGlyphs.devices,
                  color: scheme.onSurfaceVariant,
                ),
                title: const Text('节点名称'),
                subtitle: Text(
                  hostname.isEmpty ? '—' : hostname,
                  key: const Key('status-hostname'),
                ),
                trailing: status == null || status.version.isEmpty
                    ? null
                    : Text(
                        'v${status.version}',
                        style: AppTextStyle.caption2
                            .of(context, emphasized: true)
                            .copyWith(color: scheme.onSurfaceVariant),
                      ),
              ),
            ],
          ),
          if (routes.isNotEmpty)
            generateSection(
              title: '子网路由',
              items: [
                DecorationListItem(
                  leading: GlyphIcon(
                    AppGlyphs.shuffle,
                    color: scheme.onSurfaceVariant,
                  ),
                  title: const Text('已接受的子网路由'),
                  subtitle: Text(
                    routes.join('\n'),
                    key: const Key('status-routes'),
                    style: AppTextStyle.footnote
                        .of(context)
                        .copyWith(
                          color: scheme.onSurfaceVariant,
                          fontFeatures: const [FontFeature.tabularFigures()],
                        ),
                  ),
                  trailing: CopyButton(
                    text: routes.join(', '),
                    tooltip: '复制子网路由',
                    message: '已复制子网路由',
                  ),
                ),
              ],
            ),
          generateSection(
            title: '健康状况',
            last: true,
            footer: status == null
                ? null
                : 'tailnet-core ${status.version.isEmpty ? '' : 'v${status.version}'}',
            items: [
              DecorationListItem(
                leading: GlyphIcon(
                  (coreHealth?.hasError ?? false)
                      ? AppGlyphs.warning
                      : AppGlyphs.verified,
                  color: (coreHealth?.hasError ?? false)
                      ? scheme.warning
                      : scheme.primary,
                ),
                title: const Text('健康摘要'),
                subtitle: Text(
                  healthSummary,
                  key: const Key('status-health-summary'),
                  maxLines: 3,
                  overflow: TextOverflow.ellipsis,
                ),
                trailing: CopyButton(
                  text: healthSummary,
                  tooltip: '复制健康摘要',
                  message: '已复制健康摘要',
                ),
              ),
              if (healthError.isNotEmpty)
                DecorationListItem(
                  leading: GlyphIcon(AppGlyphs.warning, color: scheme.warning),
                  title: const Text('健康接口不可用', key: Key('status-health-error')),
                  subtitle: Text(
                    healthError,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
              if (health.isEmpty)
                const DecorationListItem(
                  leading: GlyphIcon(AppGlyphs.verified),
                  title: Text('无异常', key: Key('status-health-ok')),
                  subtitle: Text('Tailscale 未报告健康问题'),
                )
              else
                for (final (index, item) in health.indexed)
                  DecorationListItem(
                    leading: GlyphIcon(
                      AppGlyphs.warning,
                      color: scheme.warning,
                    ),
                    title: Text(item, key: Key('status-health-item-$index')),
                  ),
            ],
          ),
        ],
      ),
    );
  }
}

class _StatusOverviewCard extends StatelessWidget {
  const _StatusOverviewCard({
    required this.state,
    required this.busy,
    required this.onLogin,
    required this.onLogout,
    required this.onChooseInterface,
  });

  final AppState state;
  final bool busy;
  final VoidCallback onLogin;
  final VoidCallback onLogout;
  final VoidCallback onChooseInterface;

  @override
  Widget build(BuildContext context) {
    final status = state.status;
    final scheme = context.colorScheme;
    final coreState = status?.state ?? CoreState.unknown;
    final color = coreStateColor(context, coreState);
    final interfaceName = state.interfaceName;
    final description = status == null && state.statusError != null
        ? '无法获取 tailnet-core 状态：${state.statusError}'
        : describeState(
            coreState,
            hasInterface: state.hasInterface,
            interfaceAvailable: status?.interface.available ?? false,
            proxyListening: status?.proxy.listening ?? false,
            proxyError: status?.proxy.error ?? '',
          );

    Widget? action;
    if (busy) {
      action = Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          ActivityIndicator(size: 18, color: scheme.primary),
          const SizedBox(width: 8),
          Text(
            '处理中…',
            style: AppTextStyle.footnote
                .of(context)
                .copyWith(color: scheme.onSurfaceVariant),
          ),
        ],
      );
    } else if (coreState == CoreState.needsLogin) {
      action = FilledButton.icon(
        key: const Key('status-login-button'),
        onPressed: onLogin,
        icon: GlyphIcon(AppGlyphs.account, size: 16, color: scheme.onPrimary),
        label: const Text('登录'),
      );
    } else if (coreState == CoreState.running || (status?.online ?? false)) {
      action = OutlinedButton.icon(
        key: const Key('status-logout-button'),
        onPressed: onLogout,
        icon: GlyphIcon(AppGlyphs.lockOpen, size: 16, color: scheme.primary),
        label: const Text('退出登录'),
      );
    } else if (coreState == CoreState.unconfigured ||
        (!state.hasInterface && state.isReady)) {
      action = FilledButton.icon(
        key: const Key('status-choose-interface'),
        onPressed: onChooseInterface,
        icon: GlyphIcon(AppGlyphs.wifi, size: 16, color: scheme.onPrimary),
        label: const Text('选择网卡'),
      );
    }

    return Card(
      inert: true,
      padding: const EdgeInsets.all(20),
      child: Row(
        children: [
          Container(
            width: 52,
            height: 52,
            alignment: Alignment.center,
            decoration: ShapeDecoration(
              color: color.withValues(alpha: 0.14),
              shape: AppShape.all(16),
            ),
            child: GlyphIcon(coreStateGlyph(coreState), size: 26, color: color),
          ),
          const SizedBox(width: 16),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                Wrap(
                  crossAxisAlignment: WrapCrossAlignment.center,
                  spacing: 8,
                  runSpacing: 6,
                  children: [
                    StatusBadge(
                      key: const Key('status-state'),
                      label: coreState.label,
                      color: color,
                      glyph: coreStateGlyph(coreState),
                    ),
                    if (interfaceName.isNotEmpty)
                      Text(
                        interfaceName,
                        style: AppTextStyle.footnote
                            .of(context, emphasized: true)
                            .copyWith(color: scheme.onSurfaceVariant),
                      ),
                  ],
                ),
                const SizedBox(height: 8),
                Text(
                  description,
                  key: const Key('status-description'),
                  style: AppTextStyle.subheadline
                      .of(context)
                      .copyWith(color: scheme.onSurfaceVariant),
                ),
                if (status != null && status.backendState.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.only(top: 6),
                    child: Text(
                      '后端状态：${status.backendState}',
                      style: AppTextStyle.caption1
                          .of(context)
                          .copyWith(color: scheme.onSurfaceVariant),
                    ),
                  ),
              ],
            ),
          ),
          if (action != null) ...[const SizedBox(width: 16), action],
        ],
      ),
    );
  }
}
