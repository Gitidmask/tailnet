import 'package:flutter/foundation.dart' show ValueListenable;
import 'package:flutter/widgets.dart';
import 'package:prism_ui/icons/icons.dart';
import 'package:prism_ui/prism_ui.dart';
import 'package:tailnet/src/desktop/window_controller.dart';
import 'package:tailnet/src/ui/glyphs.dart';

const double kAppTitleBarHeight = 40;

class AppTitleBar extends StatelessWidget {
  const AppTitleBar({super.key, this.window});

  final WindowController? window;

  @override
  Widget build(BuildContext context) {
    final scheme = context.colorScheme;
    final window = this.window;
    return Container(
      key: const Key('app-title-bar'),
      height: kAppTitleBarHeight,
      decoration: BoxDecoration(
        color: scheme.chromeSurface,
        border: Border(bottom: Divider.createBorderSide(context)),
      ),
      child: Row(
        children: [
          const SizedBox(width: 14),
          Image.asset(
            'assets/app_icon.png',
            width: 20,
            height: 20,
            errorBuilder: (context, error, stackTrace) =>
                GlyphIcon(AppGlyphs.tailscale, size: 18, color: scheme.primary),
          ),
          const SizedBox(width: 8),
          Text(
            'tailnet',
            style: AppTextStyle.subheadline
                .of(context, emphasized: true)
                .copyWith(color: scheme.onSurface),
          ),
          Expanded(
            child: GestureDetector(
              key: const Key('titlebar-drag-area'),
              behavior: HitTestBehavior.opaque,
              onPanStart: (_) => window?.startDragging(),
              onDoubleTap: () => window?.toggleMaximize(),
              child: const SizedBox.expand(),
            ),
          ),
          ValueListenableBuilder<bool>(
            valueListenable: window?.isMaximized ?? const _AlwaysFalse(),
            builder: (context, maximized, _) {
              return Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  _CaptionButton(
                    key: const Key('titlebar-minimize'),
                    glyph: CaptionGlyph.minimize,
                    tooltip: '最小化',
                    onPressed: window?.minimize,
                  ),
                  _CaptionButton(
                    key: const Key('titlebar-maximize'),
                    glyph: maximized
                        ? CaptionGlyph.restore
                        : CaptionGlyph.maximize,
                    tooltip: maximized ? '还原' : '最大化',
                    onPressed: window?.toggleMaximize,
                  ),
                  _CaptionButton(
                    key: const Key('titlebar-close'),
                    glyph: CaptionGlyph.close,
                    tooltip: '关闭到托盘',
                    destructive: true,
                    onPressed: window?.closeToTray,
                  ),
                ],
              );
            },
          ),
        ],
      ),
    );
  }
}

class _AlwaysFalse implements ValueListenable<bool> {
  const _AlwaysFalse();

  @override
  bool get value => false;

  @override
  void addListener(VoidCallback listener) {}

  @override
  void removeListener(VoidCallback listener) {}
}

class _CaptionButton extends StatefulWidget {
  const _CaptionButton({
    super.key,
    required this.glyph,
    required this.tooltip,
    required this.onPressed,
    this.destructive = false,
  });

  final CaptionGlyph glyph;
  final String tooltip;
  final VoidCallback? onPressed;
  final bool destructive;

  @override
  State<_CaptionButton> createState() => _CaptionButtonState();
}

class _CaptionButtonState extends State<_CaptionButton> {
  bool _hovered = false;
  bool _pressed = false;

  @override
  Widget build(BuildContext context) {
    final scheme = context.colorScheme;
    final enabled = widget.onPressed != null;
    Color? background;
    var foreground = scheme.onSurface;
    if (!enabled) {
      foreground = scheme.onSurface.withValues(alpha: 0.38);
    } else if (widget.destructive) {
      if (_hovered || _pressed) {
        background = scheme.error;
        foreground = scheme.onError;
      }
    } else if (_pressed) {
      background = scheme.onSurfaceVariant.withValues(alpha: 0.14);
    } else if (_hovered) {
      background = scheme.onSurfaceVariant.withValues(alpha: 0.08);
    }
    return Tooltip(
      message: widget.tooltip,
      child: MouseRegion(
        cursor: enabled ? SystemMouseCursors.click : SystemMouseCursors.basic,
        onEnter: (_) {
          if (enabled) {
            setState(() => _hovered = true);
          }
        },
        onExit: (_) {
          if (_hovered || _pressed) {
            setState(() {
              _hovered = false;
              _pressed = false;
            });
          }
        },
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTapDown: enabled ? (_) => setState(() => _pressed = true) : null,
          onTapUp: enabled ? (_) => setState(() => _pressed = false) : null,
          onTapCancel: enabled ? () => setState(() => _pressed = false) : null,
          onTap: widget.onPressed,
          child: AnimatedContainer(
            duration: const Duration(milliseconds: 80),
            width: 46,
            height: kAppTitleBarHeight,
            color: background,
            alignment: Alignment.center,
            child: IconTheme(
              data: IconThemeData(color: foreground, size: 10),
              child: CaptionIcon(widget.glyph),
            ),
          ),
        ),
      ),
    );
  }
}
