import 'package:flutter/widgets.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:prism_ui/icons/icons.dart';
import 'package:prism_ui/prism_ui.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/app_state.dart';
import 'package:tailnet/src/state/providers.dart';
import 'package:tailnet/src/ui/glyphs.dart';
import 'package:tailnet/src/ui/widgets/common.dart';

const double kSidebarWidth = 228;

class AppSidebar extends ConsumerWidget {
  const AppSidebar({super.key, required this.state});

  final AppState state;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final scheme = context.colorScheme;
    final section = ref.watch(navigationProvider);
    void select(AppSection target) {
      ref.read(navigationProvider.notifier).select(target);
    }

    return Container(
      key: const Key('app-sidebar'),
      width: kSidebarWidth,
      decoration: BoxDecoration(
        color: scheme.chromeSurface,
        border: Border(right: Divider.createBorderSide(context)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const SizedBox(height: 12),
          Padding(
            padding: const EdgeInsets.fromLTRB(20, 0, 20, 8),
            child: Text(
              '导航',
              style: AppTextStyle.caption2
                  .of(context, emphasized: true)
                  .copyWith(color: scheme.onSurfaceVariant),
            ),
          ),
          _NavItem(
            key: const Key('nav-status'),
            glyph: AppGlyphs.status,
            label: '状态',
            selected: section == AppSection.status,
            onTap: () => select(AppSection.status),
          ),
          _NavItem(
            key: const Key('nav-devices'),
            glyph: AppGlyphs.devices,
            label: '设备',
            selected: section == AppSection.devices,
            onTap: () => select(AppSection.devices),
          ),
          _NavItem(
            key: const Key('nav-settings'),
            glyph: AppGlyphs.settings,
            label: '设置',
            selected: section == AppSection.settings,
            onTap: () => select(AppSection.settings),
          ),
          const Spacer(),
          Padding(
            padding: const EdgeInsets.all(12),
            child: _SidebarStatusCard(state: state),
          ),
        ],
      ),
    );
  }
}

class _NavItem extends StatelessWidget {
  const _NavItem({
    super.key,
    required this.glyph,
    required this.label,
    required this.selected,
    required this.onTap,
  });

  final Glyph glyph;
  final String label;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final scheme = context.colorScheme;
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 2),
      child: PressRegion(
        onTap: onTap,
        shape: AppShape.all(10),
        fill: selected ? scheme.onSurface.withValues(alpha: 0.08) : null,
        overlay: PressRegion.pressOverlay,
        child: SizedBox(
          height: 42,
          child: Row(
            children: [
              const SizedBox(width: 8),
              AnimatedContainer(
                duration: const Duration(milliseconds: 160),
                width: 3,
                height: 18,
                decoration: ShapeDecoration(
                  color: selected ? scheme.primary : Colors.transparent,
                  shape: AppShape.full,
                ),
              ),
              const SizedBox(width: 10),
              GlyphIcon(
                glyph,
                size: 20,
                color: selected ? scheme.primary : scheme.onSurfaceVariant,
              ),
              const SizedBox(width: 12),
              Text(
                label,
                style: AppTextStyle.subheadline
                    .of(context, emphasized: selected)
                    .copyWith(
                      color: selected
                          ? scheme.onSurface
                          : scheme.onSurfaceVariant,
                    ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _SidebarStatusCard extends ConsumerWidget {
  const _SidebarStatusCard({required this.state});

  final AppState state;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final scheme = context.colorScheme;
    final status = state.status;
    final coreState = status?.state ?? CoreState.unknown;
    final color = coreStateColor(context, coreState);
    final proxyListening = status?.proxy.listening ?? false;
    final proxyAddress = (status?.proxy.address.trim().isNotEmpty ?? false)
        ? status!.proxy.address.trim()
        : (state.config?.listenAddr.trim() ?? '');
    final interfaceName = state.interfaceName;
    return Card(
      inert: true,
      radius: 14,
      padding: const EdgeInsets.all(12),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: [
          Row(
            children: [
              Container(
                width: 8,
                height: 8,
                decoration: BoxDecoration(color: color, shape: BoxShape.circle),
              ),
              const SizedBox(width: 7),
              Expanded(
                child: Text(
                  coreState.label,
                  key: const Key('sidebar-status'),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: AppTextStyle.subheadline
                      .of(context, emphasized: true)
                      .copyWith(color: scheme.onSurface),
                ),
              ),
            ],
          ),
          const SizedBox(height: 8),
          Row(
            children: [
              GlyphIcon(
                AppGlyphs.shuffle,
                size: 14,
                color: scheme.onSurfaceVariant,
              ),
              const SizedBox(width: 6),
              Expanded(
                child: Text(
                  proxyAddress.isEmpty ? '代理未监听' : proxyAddress,
                  key: const Key('sidebar-proxy'),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: AppTextStyle.caption1
                      .of(context)
                      .copyWith(color: scheme.onSurfaceVariant),
                ),
              ),
              if (proxyAddress.isNotEmpty)
                CopyButton(
                  text: proxyAddress,
                  tooltip: '复制代理地址',
                  message: '已复制代理地址',
                  iconSize: 13,
                ),
            ],
          ),
          const SizedBox(height: 2),
          Text(
            proxyListening ? '代理监听中' : '代理未监听',
            style: AppTextStyle.caption2
                .of(context)
                .copyWith(
                  color: proxyListening
                      ? scheme.success
                      : scheme.onSurfaceVariant,
                ),
          ),
          if (interfaceName.isNotEmpty) ...[
            const SizedBox(height: 2),
            Text(
              '网卡 $interfaceName',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: AppTextStyle.caption2
                  .of(context)
                  .copyWith(color: scheme.onSurfaceVariant),
            ),
          ],
        ],
      ),
    );
  }
}
