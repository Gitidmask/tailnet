import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:prism_ui/icons/icons.dart';
import 'package:prism_ui/prism_ui.dart';
import 'package:tailnet/src/core/api.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/providers.dart';
import 'package:tailnet/src/ui/glyphs.dart';

Color coreStateColor(BuildContext context, CoreState state) {
  final scheme = context.colorScheme;
  return switch (state) {
    CoreState.running => scheme.success,
    CoreState.starting => scheme.primary,
    CoreState.needsLogin || CoreState.needsApproval => scheme.warning,
    CoreState.failed => scheme.error,
    CoreState.unconfigured ||
    CoreState.stopped ||
    CoreState.unknown => scheme.onSurfaceVariant,
  };
}

Glyph coreStateGlyph(CoreState state) {
  return switch (state) {
    CoreState.running => AppGlyphs.verified,
    CoreState.starting => AppGlyphs.clock,
    CoreState.needsLogin => AppGlyphs.account,
    CoreState.needsApproval => AppGlyphs.warning,
    CoreState.failed => AppGlyphs.error,
    CoreState.unconfigured => AppGlyphs.wifi,
    CoreState.stopped || CoreState.unknown => AppGlyphs.status,
  };
}

String errorTextOf(Object error) {
  if (error is ApiException) {
    return error.message;
  }
  final text = error.toString();
  return text.startsWith('Exception: ') ? text.substring(11) : text;
}

String osLabel(String os) {
  final lower = os.trim().toLowerCase();
  return switch (lower) {
    'windows' => 'Windows',
    'linux' => 'Linux',
    'android' => 'Android',
    'ios' => 'iOS',
    'macos' => 'macOS',
    'freebsd' => 'FreeBSD',
    'openbsd' => 'OpenBSD',
    '' => '',
    _ => os.trim(),
  };
}

String formatPingResult(PingResult result, {Peer? peer}) {
  final mode = result.direct ? '直连' : '中继';
  final relay = result.relayLabel.isNotEmpty
      ? result.relayLabel
      : (peer?.relayLabel ?? '');
  if (!result.direct && relay.isNotEmpty) {
    return '${result.latencyMs} ms · $mode · $relay';
  }
  return '${result.latencyMs} ms · $mode';
}

enum NoticeLevel { info, success, warning, error }

class NoticeBanner extends StatelessWidget {
  const NoticeBanner({
    super.key,
    required this.message,
    this.title,
    this.level = NoticeLevel.info,
    this.glyph,
    this.action,
    this.padding = const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
  });

  final String message;
  final String? title;
  final NoticeLevel level;
  final Glyph? glyph;
  final Widget? action;
  final EdgeInsets padding;

  @override
  Widget build(BuildContext context) {
    final scheme = context.colorScheme;
    final (fill, foreground, defaultGlyph) = switch (level) {
      NoticeLevel.info => (
        scheme.primaryContainer,
        scheme.onPrimaryContainer,
        AppGlyphs.info,
      ),
      NoticeLevel.success => (
        scheme.successContainer,
        scheme.onSuccessContainer,
        AppGlyphs.verified,
      ),
      NoticeLevel.warning => (
        scheme.warningContainer,
        scheme.onWarningContainer,
        AppGlyphs.warning,
      ),
      NoticeLevel.error => (
        scheme.errorContainer,
        scheme.onErrorContainer,
        AppGlyphs.error,
      ),
    };
    final title = this.title;
    return Container(
      decoration: ShapeDecoration(
        color: fill,
        shape: AppShape.all(AppCorner.md),
      ),
      padding: padding,
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.center,
        children: [
          GlyphIcon(glyph ?? defaultGlyph, size: 20, color: foreground),
          const SizedBox(width: 10),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                if (title != null)
                  Text(
                    title,
                    style: AppTextStyle.subheadline
                        .of(context, emphasized: true)
                        .copyWith(color: foreground),
                  ),
                if (title != null) const SizedBox(height: 2),
                Text(
                  message,
                  style:
                      (title == null
                              ? AppTextStyle.subheadline.of(
                                  context,
                                  emphasized: true,
                                )
                              : AppTextStyle.footnote.of(context))
                          .copyWith(color: foreground),
                ),
              ],
            ),
          ),
          if (action != null) ...[const SizedBox(width: 10), action!],
        ],
      ),
    );
  }
}

class StatusBadge extends StatelessWidget {
  const StatusBadge({
    super.key,
    required this.label,
    required this.color,
    this.glyph,
  });

  final String label;
  final Color color;
  final Glyph? glyph;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
      decoration: ShapeDecoration(
        color: color.withValues(alpha: 0.14),
        shape: AppShape.full,
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (glyph != null)
            GlyphIcon(glyph!, size: 13, color: color)
          else
            Container(
              width: 7,
              height: 7,
              decoration: BoxDecoration(color: color, shape: BoxShape.circle),
            ),
          const SizedBox(width: 5),
          Text(
            label,
            style: AppTextStyle.caption1
                .of(context, emphasized: true)
                .copyWith(color: color),
          ),
        ],
      ),
    );
  }
}

class PageHeader extends StatelessWidget {
  const PageHeader({
    super.key,
    required this.title,
    this.subtitle,
    this.trailing,
  });

  final String title;
  final String? subtitle;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final scheme = context.colorScheme;
    final subtitle = this.subtitle;
    return Padding(
      padding: const EdgeInsets.fromLTRB(20, 16, 20, 0),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(
                  title,
                  style: AppTextStyle.pageTitle
                      .of(context, emphasized: true)
                      .copyWith(color: scheme.onSurface),
                ),
                if (subtitle != null)
                  Padding(
                    padding: const EdgeInsets.only(top: 2),
                    child: Text(
                      subtitle,
                      style: AppTextStyle.footnote
                          .of(context)
                          .copyWith(color: scheme.onSurfaceVariant),
                    ),
                  ),
              ],
            ),
          ),
          if (trailing != null) ...[const SizedBox(width: 12), trailing!],
        ],
      ),
    );
  }
}

class ActionIconButton extends StatelessWidget {
  const ActionIconButton({
    super.key,
    required this.glyph,
    required this.tooltip,
    required this.onPressed,
    this.color,
    this.filled = true,
    this.size = 18,
  });

  final Glyph glyph;
  final String tooltip;
  final VoidCallback? onPressed;
  final Color? color;
  final bool filled;
  final double size;

  @override
  Widget build(BuildContext context) {
    final scheme = context.colorScheme;
    return IconButton(
      onPressed: onPressed,
      tooltip: tooltip,
      icon: GlyphIcon(
        glyph,
        size: size,
        color: color ?? scheme.onSurfaceVariant,
      ),
      style: ButtonStyle(
        shape: filled ? AppShape.full : AppShape.all(8),
        padding: const EdgeInsets.all(7),
        minimumSize: const Size.square(32),
        maximumSize: const Size.square(32),
        iconSize: size,
        tapTargetSize: TapTargetSize.shrinkWrap,
        pressLook: PressLook.tint,
        backgroundColor: filled
            ? WidgetStatePropertyAll<Color?>(
                scheme.onSurface.withValues(alpha: 0.06),
              )
            : null,
      ),
    );
  }
}

Future<void> copyWithFeedback(
  BuildContext context,
  WidgetRef ref,
  String text, {
  String message = '已复制',
}) async {
  if (text.trim().isEmpty) {
    return;
  }
  await ref.read(clipboardWriterProvider)(text);
  if (!context.mounted) {
    return;
  }
  BannerHost.maybeOf(context)?.show(message, level: BannerLevel.success);
}

class CopyButton extends ConsumerWidget {
  const CopyButton({
    super.key,
    required this.text,
    this.tooltip = '复制',
    this.message = '已复制',
    this.iconSize = 14,
    this.color,
  });

  final String text;
  final String tooltip;
  final String message;
  final double iconSize;
  final Color? color;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final scheme = context.colorScheme;
    final enabled = text.trim().isNotEmpty;
    return Semantics(
      label: tooltip,
      button: enabled,
      child: PressRegion(
        onTap: enabled
            ? () => copyWithFeedback(context, ref, text, message: message)
            : null,
        shape: AppShape.all(7),
        overlay: PressRegion.hoverOverlay,
        child: Padding(
          padding: const EdgeInsets.all(4),
          child: GlyphIcon(
            AppGlyphs.copy,
            size: iconSize,
            color: enabled
                ? (color ?? scheme.onSurfaceVariant)
                : scheme.onSurface.withValues(alpha: 0.3),
          ),
        ),
      ),
    );
  }
}

String describeState(
  CoreState state, {
  required bool hasInterface,
  required bool interfaceAvailable,
  required bool proxyListening,
  required String proxyError,
}) {
  switch (state) {
    case CoreState.unconfigured:
      return hasInterface
          ? '配置已保存，等待 tailnet-core 应用。'
          : '尚未选择网卡。请先在设置中选择要绑定的网络接口。';
    case CoreState.starting:
      return '正在启动 Tailscale 内核并绑定所选网卡…';
    case CoreState.needsLogin:
      return '需要登录 Tailscale 账号才能加入 tailnet。';
    case CoreState.needsApproval:
      return '此设备正在等待管理员在 Tailscale 控制台批准。';
    case CoreState.running:
      if (proxyError.isNotEmpty) {
        return '已加入 tailnet，但本地代理异常：$proxyError';
      }
      if (!proxyListening) {
        return '已加入 tailnet，本地代理尚未开始监听。';
      }
      return interfaceAvailable || !hasInterface
          ? '已加入 tailnet，本地代理正在监听。'
          : '所选网卡不可用，连接已中止。';
    case CoreState.stopped:
      return 'Tailscale 已停止，本地代理已关闭。';
    case CoreState.failed:
      return 'tailnet-core 报告失败，请查看下方错误信息。';
    case CoreState.unknown:
      return '正在等待 tailnet-core 状态…';
  }
}

String? validateListenAddr(String value) {
  final text = value.trim();
  if (text.isEmpty) {
    return '请输入监听地址';
  }
  final match = RegExp(r'^(\[[^\]]+\]|[^:]+):(\d+)$').firstMatch(text);
  if (match == null) {
    return '格式应为 127.0.0.1:7891 或 [::1]:7891';
  }
  final host = match.group(1)!;
  final port = int.tryParse(match.group(2)!) ?? 0;
  final hostValid = switch (host) {
    '127.0.0.1' || 'localhost' || '[::1]' => true,
    _ => false,
  };
  if (!hostValid) {
    return '仅支持回环地址 127.0.0.1、localhost 或 [::1]';
  }
  if (port < 1 || port > 65535) {
    return '端口需在 1-65535 之间';
  }
  return null;
}

String? validateControlUrl(String value) {
  final text = value.trim();
  if (text.isEmpty) {
    return null;
  }
  final uri = Uri.tryParse(text);
  if (uri == null ||
      (uri.scheme != 'http' && uri.scheme != 'https') ||
      uri.host.isEmpty) {
    return '请输入有效的 http:// 或 https:// 地址';
  }
  return null;
}

String? validateHostname(String value) {
  final text = value.trim();
  if (text.contains(RegExp(r'\s'))) {
    return '主机名不能包含空白字符';
  }
  return null;
}

String? validateExitNode(String value) {
  final text = value.trim();
  if (text.contains(RegExp(r'\s'))) {
    return '出口节点不能包含空白字符';
  }
  return null;
}
