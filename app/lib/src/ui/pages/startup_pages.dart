import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:prism_ui/icons/icons.dart';
import 'package:prism_ui/prism_ui.dart';
import 'package:tailnet/src/desktop/desktop_scope.dart';
import 'package:tailnet/src/state/app_state.dart';
import 'package:tailnet/src/state/tailnet_controller.dart';
import 'package:tailnet/src/ui/glyphs.dart';
import 'package:tailnet/src/ui/widgets/common.dart';

class StartupLoadingPage extends StatelessWidget {
  const StartupLoadingPage({super.key});

  @override
  Widget build(BuildContext context) {
    final scheme = context.colorScheme;
    return Surface(
      color: SurfaceLevel.page.colorOf(scheme),
      child: Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Image.asset(
              'assets/app_icon.png',
              width: 64,
              height: 64,
              errorBuilder: (context, error, stackTrace) => GlyphIcon(
                AppGlyphs.tailscale,
                size: 56,
                color: scheme.primary,
              ),
            ),
            const SizedBox(height: 18),
            Text(
              'tailnet',
              style: AppTextStyle.title2
                  .of(context, emphasized: true)
                  .copyWith(color: scheme.onSurface),
            ),
            const SizedBox(height: 6),
            Text(
              '正在启动 tailnet-core…',
              key: const Key('startup-loading'),
              style: AppTextStyle.subheadline
                  .of(context)
                  .copyWith(color: scheme.onSurfaceVariant),
            ),
            const SizedBox(height: 18),
            ActivityIndicator(size: 28, color: scheme.primary),
          ],
        ),
      ),
    );
  }
}

class StartupErrorPage extends ConsumerWidget {
  const StartupErrorPage({super.key, required this.state});

  final AppState state;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final scheme = context.colorScheme;
    final desktop = DesktopScope.maybeOf(context);
    final stderrTail = state.startupStderrTail.trim();
    final logPath = state.startupLogPath?.trim() ?? '';
    return Surface(
      key: const Key('startup-error-page'),
      color: SurfaceLevel.page.colorOf(scheme),
      child: Center(
        child: SingleChildScrollView(
          padding: const EdgeInsets.all(28),
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 640),
            child: Card(
              inert: true,
              padding: const EdgeInsets.all(24),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                mainAxisSize: MainAxisSize.min,
                children: [
                  Row(
                    children: [
                      Container(
                        width: 48,
                        height: 48,
                        alignment: Alignment.center,
                        decoration: ShapeDecoration(
                          color: scheme.errorContainer,
                          shape: AppShape.all(14),
                        ),
                        child: GlyphIcon(
                          AppGlyphs.error,
                          size: 24,
                          color: scheme.onErrorContainer,
                        ),
                      ),
                      const SizedBox(width: 14),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Text(
                              'tailnet 无法启动',
                              key: const Key('startup-error-title'),
                              style: AppTextStyle.title2
                                  .of(context, emphasized: true)
                                  .copyWith(color: scheme.onSurface),
                            ),
                            const SizedBox(height: 2),
                            Text(
                              '无法启动或连接 tailnet-core 后台服务',
                              style: AppTextStyle.footnote
                                  .of(context)
                                  .copyWith(color: scheme.onSurfaceVariant),
                            ),
                          ],
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 18),
                  NoticeBanner(
                    key: const Key('startup-error'),
                    level: NoticeLevel.error,
                    title: '错误信息',
                    message: state.startupError ?? '未知错误',
                  ),
                  if (stderrTail.isNotEmpty) ...[
                    const SizedBox(height: 16),
                    Text(
                      'stderr 输出',
                      style: AppTextStyle.subheadline
                          .of(context, emphasized: true)
                          .copyWith(color: scheme.onSurface),
                    ),
                    const SizedBox(height: 6),
                    Container(
                      key: const Key('startup-stderr'),
                      width: double.infinity,
                      constraints: const BoxConstraints(maxHeight: 180),
                      padding: const EdgeInsets.all(12),
                      decoration: ShapeDecoration(
                        color: scheme.surfaceContainerHighest,
                        shape: AppShape.all(12),
                      ),
                      child: SingleChildScrollView(
                        child: SelectableText(
                          stderrTail,
                          style: AppTextStyle.caption1
                              .of(context)
                              .copyWith(
                                color: scheme.onSurfaceVariant,
                                fontFamily: 'Consolas',
                              ),
                        ),
                      ),
                    ),
                  ],
                  if (logPath.isNotEmpty) ...[
                    const SizedBox(height: 16),
                    Row(
                      children: [
                        GlyphIcon(
                          AppGlyphs.dns,
                          size: 18,
                          color: scheme.onSurfaceVariant,
                        ),
                        const SizedBox(width: 8),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              Text(
                                '日志路径',
                                style: AppTextStyle.caption1
                                    .of(context)
                                    .copyWith(color: scheme.onSurfaceVariant),
                              ),
                              SelectableText(
                                logPath,
                                key: const Key('startup-log-path'),
                                style: AppTextStyle.footnote
                                    .of(context)
                                    .copyWith(color: scheme.onSurface),
                              ),
                            ],
                          ),
                        ),
                        CopyButton(
                          text: logPath,
                          tooltip: '复制日志路径',
                          message: '已复制日志路径',
                        ),
                      ],
                    ),
                  ],
                  const SizedBox(height: 22),
                  Row(
                    mainAxisAlignment: MainAxisAlignment.end,
                    children: [
                      if (desktop?.onQuit != null)
                        TextButton(
                          key: const Key('startup-quit'),
                          onPressed: () => desktop!.onQuit!(),
                          child: const Text('退出 tailnet'),
                        ),
                      const SizedBox(width: 8),
                      FilledButton.icon(
                        key: const Key('startup-retry'),
                        onPressed: () => ref
                            .read(tailnetControllerProvider.notifier)
                            .retryStartup(),
                        icon: GlyphIcon(
                          AppGlyphs.refresh,
                          size: 16,
                          color: scheme.onPrimary,
                        ),
                        label: const Text('重试'),
                      ),
                    ],
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}
