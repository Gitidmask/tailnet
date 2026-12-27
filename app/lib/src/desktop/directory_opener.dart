import 'dart:io';

Future<void> openDirectoryInExplorer(String path) async {
  final target = path.trim();
  if (target.isEmpty) {
    throw ArgumentError.value(path, 'path', '目录为空');
  }
  await Directory(target).create(recursive: true);
  if (Platform.isWindows) {
    await Process.start('explorer.exe', [
      target,
    ], mode: ProcessStartMode.detached);
    return;
  }
  final executable = Platform.isMacOS ? 'open' : 'xdg-open';
  await Process.start(executable, [target], mode: ProcessStartMode.detached);
}
