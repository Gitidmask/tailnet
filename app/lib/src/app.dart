import 'package:flutter/widgets.dart';
import 'package:prism_ui/prism_ui.dart';
import 'package:tailnet/src/desktop/desktop_scope.dart';
import 'package:tailnet/src/desktop/tray_controller.dart';
import 'package:tailnet/src/desktop/window_controller.dart';
import 'package:tailnet/src/theme.dart';
import 'package:tailnet/src/ui/l10n.dart';
import 'package:tailnet/src/ui/shell.dart';

class TailnetApp extends StatelessWidget {
  const TailnetApp({super.key, this.window, this.tray, this.onQuit});

  final WindowController? window;
  final TrayController? tray;
  final Future<void> Function()? onQuit;

  @override
  Widget build(BuildContext context) {
    return DesktopScope(
      window: window,
      tray: tray,
      onQuit: onQuit,
      child: PrismApp(
        title: 'tailnet',
        debugShowCheckedModeBanner: false,
        theme: buildTailnetTheme(Brightness.light),
        darkTheme: buildTailnetTheme(Brightness.dark),
        themeMode: ThemeMode.system,
        locale: const Locale('zh', 'CN'),
        supportedLocales: const [Locale('zh', 'CN'), Locale('en', 'US')],
        localizationsDelegates: const [TailnetUiLocalizationsDelegate()],
        builder: (context, child) {
          final size = MediaQuery.sizeOf(context);
          return ViewScope(
            size: size,
            isMobile: size.width < 700,
            child: child!,
          );
        },
        home: const AppRoot(),
      ),
    );
  }
}
