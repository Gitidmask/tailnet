import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:prism_ui/prism_ui.dart';
import 'package:tailnet/src/desktop/desktop_scope.dart';
import 'package:tailnet/src/desktop/window_controller.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/app_state.dart';
import 'package:tailnet/src/state/providers.dart';
import 'package:tailnet/src/state/tailnet_controller.dart';
import 'package:tailnet/src/ui/pages/devices_page.dart';
import 'package:tailnet/src/ui/pages/settings_page.dart';
import 'package:tailnet/src/ui/pages/startup_pages.dart';
import 'package:tailnet/src/ui/pages/status_page.dart';
import 'package:tailnet/src/ui/sidebar.dart';
import 'package:tailnet/src/ui/title_bar.dart';
import 'package:tailnet/src/ui/widgets/common.dart';

class AppRoot extends ConsumerStatefulWidget {
  const AppRoot({super.key});

  @override
  ConsumerState<AppRoot> createState() => _AppRootState();
}

class _AppRootState extends ConsumerState<AppRoot> {
  String? _lastTooltip;

  String _tooltipFor(AppState state) {
    return switch (state.phase) {
      AppPhase.starting => 'tailnet · 启动中',
      AppPhase.failed => 'tailnet · 启动失败',
      AppPhase.ready => 'tailnet · ${state.status?.state.label ?? '未知'}',
    };
  }

  @override
  Widget build(BuildContext context) {
    final state = ref.watch(tailnetControllerProvider);
    final desktop = DesktopScope.maybeOf(context);

    ref.listen<AppPhase>(
      tailnetControllerProvider.select((value) => value.phase),
      (previous, next) {
        if (next == AppPhase.ready && previous != AppPhase.ready) {
          final current = ref.read(tailnetControllerProvider);
          if (!current.hasInterface) {
            ref.read(navigationProvider.notifier).select(AppSection.settings);
          }
        }
      },
    );
    ref.listen<AppState>(tailnetControllerProvider, (previous, next) {
      final tray = desktop?.tray;
      if (tray == null) {
        return;
      }
      final tooltip = _tooltipFor(next);
      if (tooltip != _lastTooltip) {
        _lastTooltip = tooltip;
        unawaited(tray.setToolTip(tooltip));
      }
    });

    return switch (state.phase) {
      AppPhase.starting => const StartupLoadingPage(),
      AppPhase.failed => StartupErrorPage(state: state),
      AppPhase.ready => HomeShell(state: state, window: desktop?.window),
    };
  }
}

class HomeShell extends ConsumerWidget {
  const HomeShell({super.key, required this.state, this.window});

  final AppState state;
  final WindowController? window;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final scheme = context.colorScheme;
    final section = ref.watch(navigationProvider);
    final status = state.status;
    final statusError = state.statusError?.trim() ?? '';
    final runtimeErrors = <String>[
      if (status != null) ...[
        status.error.trim(),
        status.proxy.error.trim(),
        status.interface.error.trim(),
      ],
    ].where((line) => line.isNotEmpty).toSet().toList();
    final runtimeError = runtimeErrors.isNotEmpty
        ? runtimeErrors.join('\n')
        : (status?.state == CoreState.failed ? 'tailnet-core 报告失败。' : '');
    final interfaceUnavailable = state.interfaceUnavailable;
    final interfaceError = status?.interface.error.trim() ?? '';

    return Surface(
      color: SurfaceLevel.page.colorOf(scheme),
      child: Column(
        children: [
          AppTitleBar(window: window),
          Expanded(
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                AppSidebar(state: state),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      if (runtimeError.isNotEmpty)
                        Padding(
                          padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
                          child: NoticeBanner(
                            key: const Key('status-error-banner'),
                            level: NoticeLevel.error,
                            title: 'Tailnet 运行错误',
                            message: runtimeError,
                          ),
                        ),
                      if (statusError.isNotEmpty)
                        Padding(
                          padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
                          child: NoticeBanner(
                            key: const Key('status-poll-error-banner'),
                            level: NoticeLevel.error,
                            title: '状态同步失败',
                            message: statusError,
                            action: TextButton(
                              key: const Key('status-poll-retry'),
                              onPressed: () {
                                ref
                                    .read(tailnetControllerProvider.notifier)
                                    .refreshStatus()
                                    .catchError((Object _) {});
                              },
                              child: const Text('重试'),
                            ),
                          ),
                        ),
                      if (interfaceUnavailable)
                        Padding(
                          padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
                          child: NoticeBanner(
                            key: const Key('network-binding-banner'),
                            level: NoticeLevel.warning,
                            title: '网卡不可用',
                            message:
                                '所选网卡「${state.interfaceName}」当前不可用'
                                '${interfaceError.isNotEmpty ? '：$interfaceError' : ''}。'
                                'tailnet 已中止连接，待网卡恢复后会自动重试。',
                            action: TextButton(
                              key: const Key('banner-go-settings'),
                              onPressed: () => ref
                                  .read(navigationProvider.notifier)
                                  .select(AppSection.settings),
                              child: const Text('去设置'),
                            ),
                          ),
                        ),
                      Expanded(
                        child: switch (section) {
                          AppSection.status => const StatusPage(),
                          AppSection.devices => const DevicesPage(),
                          AppSection.settings => const SettingsPage(),
                        },
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
