import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:tailnet/src/desktop/directory_opener.dart';
import 'package:tailnet/src/state/session.dart';
import 'package:url_launcher/url_launcher.dart';

export 'package:tailnet/src/state/session.dart';

enum AppSection { status, devices, settings }

class NavigationNotifier extends Notifier<AppSection> {
  @override
  AppSection build() => AppSection.status;

  void select(AppSection section) {
    if (state != section) {
      state = section;
    }
  }
}

final navigationProvider = NotifierProvider<NavigationNotifier, AppSection>(
  NavigationNotifier.new,
);

final sidecarStarterProvider = Provider<SidecarSessionStarter>(
  (ref) => startRealSidecarSession,
);

final pollIntervalProvider = Provider<Duration?>(
  (ref) => const Duration(seconds: 1),
);

final clipboardWriterProvider = Provider<Future<void> Function(String text)>(
  (ref) =>
      (text) => Clipboard.setData(ClipboardData(text: text)),
);

final urlOpenerProvider = Provider<Future<bool> Function(Uri uri)>(
  (ref) =>
      (uri) => launchUrl(uri, mode: LaunchMode.externalApplication),
);

final directoryOpenerProvider = Provider<Future<void> Function(String path)>(
  (ref) => openDirectoryInExplorer,
);
