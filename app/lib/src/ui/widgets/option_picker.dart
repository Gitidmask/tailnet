import 'package:flutter/widgets.dart';
import 'package:prism_ui/icons/icons.dart';
import 'package:prism_ui/prism_ui.dart';
import 'package:tailnet/src/ui/glyphs.dart';
import 'package:tailnet/src/ui/widgets/common.dart';

enum OptionSelectionIndicator { check, radio }

class PickerOption {
  const PickerOption({
    required this.value,
    required this.title,
    this.subtitle,
    this.trailingLabel,
    this.enabled = true,
    this.key,
    this.selectedKey,
    this.radioKey,
  });

  final String value;
  final String title;
  final String? subtitle;
  final String? trailingLabel;
  final bool enabled;
  final Key? key;
  final Key? selectedKey;
  final Key? radioKey;
}

Future<String?> showOptionPickerDialog({
  required BuildContext context,
  required String title,
  String? subtitle,
  required String selectedValue,
  required List<PickerOption> options,
  OptionSelectionIndicator selectionIndicator = OptionSelectionIndicator.check,
}) {
  return showFloatingDialog<String>(
    context: context,
    child: OptionPickerDialog(
      title: title,
      subtitle: subtitle,
      selectedValue: selectedValue,
      options: options,
      selectionIndicator: selectionIndicator,
    ),
  );
}

class OptionPickerDialog extends StatelessWidget {
  const OptionPickerDialog({
    super.key,
    required this.title,
    this.subtitle,
    required this.selectedValue,
    required this.options,
    this.selectionIndicator = OptionSelectionIndicator.check,
  });

  final String title;
  final String? subtitle;
  final String selectedValue;
  final List<PickerOption> options;
  final OptionSelectionIndicator selectionIndicator;

  @override
  Widget build(BuildContext context) {
    final scheme = context.colorScheme;
    final subtitle = this.subtitle;
    final insets = MediaQuery.viewInsetsOf(context);
    return Padding(
      padding: EdgeInsets.fromLTRB(
        24 + insets.left,
        24 + insets.top,
        24 + insets.right,
        24 + insets.bottom,
      ),
      child: Align(
        alignment: Alignment.center,
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 448, maxHeight: 500),
          child: Container(
            key: const Key('option-picker-dialog'),
            width: 448,
            clipBehavior: Clip.antiAlias,
            decoration: ShapeDecoration(
              color: SurfaceLevel.floatingOf(scheme).colorOf(scheme),
              shape: AppShape.all(AppCorner.alert),
            ),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Padding(
                  padding: const EdgeInsets.fromLTRB(22, 20, 22, 8),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(
                        title,
                        style: AppTextStyle.headline
                            .of(context, emphasized: true)
                            .copyWith(color: scheme.onSurface),
                      ),
                      if (subtitle != null)
                        Padding(
                          padding: const EdgeInsets.only(top: 4),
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
                Flexible(
                  child: SingleChildScrollView(
                    padding: const EdgeInsets.fromLTRB(10, 4, 10, 12),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        for (final option in options)
                          _OptionTile(
                            option: option,
                            selected: option.value == selectedValue,
                            selectionIndicator: selectionIndicator,
                            onTap: option.enabled
                                ? () => Navigator.of(context).pop(option.value)
                                : null,
                          ),
                      ],
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _OptionTile extends StatelessWidget {
  const _OptionTile({
    required this.option,
    required this.selected,
    required this.selectionIndicator,
    required this.onTap,
  });

  final PickerOption option;
  final bool selected;
  final OptionSelectionIndicator selectionIndicator;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final scheme = context.colorScheme;
    final subtitle = option.subtitle;
    final trailingLabel = option.trailingLabel;
    final radio = selectionIndicator == OptionSelectionIndicator.radio;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 2),
      child: Semantics(
        checked: radio ? selected : null,
        inMutuallyExclusiveGroup: radio ? true : null,
        child: PressRegion(
          key: option.key,
          onTap: onTap,
          shape: AppShape.all(12),
          fill: selected
              ? scheme.primary.withValues(alpha: 0.12)
              : Colors.transparent,
          overlay: PressRegion.hoverOverlay,
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
            child: Row(
              children: [
                if (radio) ...[
                  OptionRadio(
                    key: option.radioKey,
                    selected: selected,
                    enabled: option.enabled,
                  ),
                  const SizedBox(width: 10),
                ],
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(
                        option.title,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: AppTextStyle.subheadline
                            .of(context, emphasized: selected)
                            .copyWith(
                              color: option.enabled
                                  ? scheme.onSurface
                                  : scheme.onSurface.withValues(alpha: 0.38),
                            ),
                      ),
                      if (subtitle != null && subtitle.isNotEmpty)
                        Padding(
                          padding: const EdgeInsets.only(top: 2),
                          child: Text(
                            subtitle,
                            maxLines: 2,
                            overflow: TextOverflow.ellipsis,
                            style: AppTextStyle.footnote
                                .of(context)
                                .copyWith(color: scheme.onSurfaceVariant),
                          ),
                        ),
                    ],
                  ),
                ),
                if (trailingLabel != null) ...[
                  const SizedBox(width: 8),
                  StatusBadge(
                    label: trailingLabel,
                    color: scheme.onSurfaceVariant,
                  ),
                ],
                if (!radio && selected) ...[
                  const SizedBox(width: 8),
                  KeyedSubtree(
                    key: option.selectedKey,
                    child: GlyphIcon(
                      AppGlyphs.check,
                      size: 18,
                      color: scheme.primary,
                    ),
                  ),
                ],
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class OptionRadio extends StatelessWidget {
  const OptionRadio({super.key, required this.selected, this.enabled = true});

  final bool selected;
  final bool enabled;

  @override
  Widget build(BuildContext context) {
    final scheme = context.colorScheme;
    final active = enabled
        ? scheme.primary
        : scheme.onSurface.withValues(alpha: 0.38);
    final idle = enabled
        ? scheme.onSurfaceVariant
        : scheme.onSurface.withValues(alpha: 0.38);
    return SizedBox.square(
      dimension: 20,
      child: DecoratedBox(
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          color: selected ? active.withValues(alpha: 0.14) : Colors.transparent,
          border: Border.all(color: selected ? active : idle, width: 2),
        ),
        child: Center(
          child: AnimatedContainer(
            duration: context.motionDuration(const Duration(milliseconds: 120)),
            curve: Curves.easeOut,
            width: selected ? 10 : 0,
            height: selected ? 10 : 0,
            decoration: BoxDecoration(shape: BoxShape.circle, color: active),
          ),
        ),
      ),
    );
  }
}
