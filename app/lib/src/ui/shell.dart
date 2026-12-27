import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:prism_ui/prism_ui.dart';
import 'package:tailnet/src/desktop/desktop_scope.dart';
import 'package:tailnet/src/desktop/tray_controller.dart';
import 'package:tailnet/src/desktop/window_controller.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/app_state.dart';
import 'package:tailnet/src/state/preferences_controller.dart';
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
  TrayPresentation? _lastPresentation;
  String? _pendingAuthUrl;
  String? _autoOpenedUrl;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) {
        return;
      }
      final state = ref.read(tailnetControllerProvider);
      _syncTray(state, DesktopScope.maybeOf(context)?.tray);
      _syncAutoOpen(state);
    });
  }

  void _syncAutoOpen(AppState state) {
    if (!mounted) {
      return;
    }
    final status = state.status;
    final url =
        state.phase == AppPhase.ready && status?.state == CoreState.needsLogin
        ? (status?.authUrl.trim() ?? '')
        : '';
    if (url.isEmpty) {
      _pendingAuthUrl = null;
      _autoOpenedUrl = null;
      return;
    }
    if (_pendingAuthUrl != url) {
      _pendingAuthUrl = url;
      _autoOpenedUrl = null;
    }
    if (!ref.read(preferencesProvider).autoOpenAuthUrl ||
        _autoOpenedUrl == url) {
      return;
    }
    _autoOpenedUrl = url;
    unawaited(_openAuthUrl(url));
  }

  Future<void> _openAuthUrl(String url) async {
    final uri = Uri.tryParse(url.trim());
    if (uri == null) {
      _showAuthError('登录地址无效：$url');
      return;
    }
    try {
      final opened = await ref.read(urlOpenerProvider)(uri);
      if (!opened && mounted) {
        _showAuthError('无法打开登录地址：$url');
      }
    } catch (error) {
      if (mounted) {
        _showAuthError('无法打开登录地址：${errorTextOf(error)}');
      }
    }
  }

  void _showAuthError(String message) {
    if (!mounted) {
      return;
    }
    BannerHost.maybeOf(context)?.show(message, level: BannerLevel.error);
  }

  void _syncTray(AppState state, TrayController? tray) {
    if (tray == null) {
      return;
    }
    final presentation = trayPresentationForState(state);
    if (presentation == _lastPresentation) {
      return;
    }
    _lastPresentation = presentation;
    unawaited(tray.applyPresentation(presentation));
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
      _syncTray(next, desktop?.tray);
      _syncAutoOpen(next);
    });
    ref.listen<AppPreferences>(preferencesProvider, (previous, next) {
      _syncAutoOpen(ref.read(tailnetControllerProvider));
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
