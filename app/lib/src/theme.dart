import 'package:flutter/foundation.dart' show defaultTargetPlatform;
import 'package:flutter/widgets.dart';
import 'package:prism_ui/prism_ui.dart';

const tailnetSeedColor = Color(0xFF3554FF);

ThemeData buildTailnetTheme(Brightness brightness) {
  final scheme = seededColorScheme(
    seedColor: tailnetSeedColor,
    brightness: brightness,
    style: ColorStyle.vivid,
  );
  return ThemeData(
    colorScheme: scheme,
    elevatedColorScheme: brightness == Brightness.dark ? scheme.elevated : null,
    fontFamilyFallback: appFontFamilyFallback(
      platform: defaultTargetPlatform,
      locales: const [Locale('zh', 'CN')],
    ),
  );
}
