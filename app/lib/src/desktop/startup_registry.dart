import 'dart:io';

const String kStartupRegistryKey =
    r'HKCU\Software\Microsoft\Windows\CurrentVersion\Run';
const String kStartupValueName = 'tailnet';

typedef ProcessRunner = Future<ProcessResult> Function(
  String executable,
  List<String> arguments,
);

class StartupRegistryException implements Exception {
  const StartupRegistryException(this.message);

  final String message;

  @override
  String toString() => message;
}

String buildStartupCommand(String executablePath) {
  final trimmed = executablePath.trim();
  if (trimmed.isEmpty) {
    throw ArgumentError.value(executablePath, 'executablePath', '路径为空');
  }
  return '"$trimmed"';
}

List<String> buildStartupAddArgs(String executablePath) {
  return [
    'add',
    kStartupRegistryKey,
    '/v',
    kStartupValueName,
    '/t',
    'REG_SZ',
    '/d',
    buildStartupCommand(executablePath),
    '/f',
  ];
}

List<String> buildStartupDeleteArgs() {
  return ['delete', kStartupRegistryKey, '/v', kStartupValueName, '/f'];
}

List<String> buildStartupQueryArgs() {
  return ['query', kStartupRegistryKey, '/v', kStartupValueName];
}

String? parseStartupRegistryQuery(String output) {
  final pattern = RegExp(
    '^\\s*${RegExp.escape(kStartupValueName)}\\s+REG_SZ\\s+(.+?)\\s*\$',
    multiLine: true,
    caseSensitive: false,
  );
  final match = pattern.firstMatch(output);
  final value = match?.group(1)?.trim() ?? '';
  return value.isEmpty ? null : value;
}

String _normalizeStartupCommand(String command) {
  var text = command.trim();
  if (text.length >= 2 && text.startsWith('"') && text.endsWith('"')) {
    text = text.substring(1, text.length - 1).trim();
  }
  return text.replaceAll('/', r'\').toLowerCase();
}

bool startupCommandMatches(String? command, String executablePath) {
  if (command == null || command.trim().isEmpty) {
    return false;
  }
  return _normalizeStartupCommand(command) ==
      _normalizeStartupCommand(buildStartupCommand(executablePath));
}

abstract class StartupRegistry {
  Future<String?> read();

  Future<void> setEnabled(bool enabled, {required String executablePath});
}

class WindowsStartupRegistry implements StartupRegistry {
  WindowsStartupRegistry({ProcessRunner? runner})
    : _runner = runner ?? Process.run;

  final ProcessRunner _runner;

  @override
  Future<String?> read() async {
    try {
      final result = await _runner('reg.exe', buildStartupQueryArgs());
      if (result.exitCode != 0) {
        return null;
      }
      return parseStartupRegistryQuery('${result.stdout}');
    } on ProcessException catch (error) {
      throw StartupRegistryException('读取开机自启失败：${error.message}');
    } on IOException catch (error) {
      throw StartupRegistryException('读取开机自启失败：$error');
    }
  }

  @override
  Future<void> setEnabled(
    bool enabled, {
    required String executablePath,
  }) async {
    final args = enabled
        ? buildStartupAddArgs(executablePath)
        : buildStartupDeleteArgs();
    try {
      final result = await _runner('reg.exe', args);
      if (result.exitCode == 0) {
        return;
      }
      final detail = '${result.stderr}'.trim().isNotEmpty
          ? '${result.stderr}'.trim()
          : '退出码 ${result.exitCode}';
      throw StartupRegistryException(
        enabled ? '写入开机自启失败：$detail' : '关闭开机自启失败：$detail',
      );
    } on StartupRegistryException {
      rethrow;
    } on ProcessException catch (error) {
      throw StartupRegistryException(
        enabled ? '写入开机自启失败：${error.message}' : '关闭开机自启失败：${error.message}',
      );
    } on IOException catch (error) {
      throw StartupRegistryException(
        enabled ? '写入开机自启失败：$error' : '关闭开机自启失败：$error',
      );
    }
  }
}
