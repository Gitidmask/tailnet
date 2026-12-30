// ignore_for_file: prefer_initializing_formals

import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter/foundation.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';
import 'package:tailnet/src/core/loopback.dart';

const kCoreExecutableName = 'tailnet-core.exe';
const kCoreLauncherName = 'tailnet-core-launcher.exe';
const kReadyPrefix = 'TAILNET_READY ';
const kDefaultReadyTimeout = Duration(seconds: 20);
const kDefaultShutdownTimeout = Duration(seconds: 3);
const kStderrTailLimit = 8192;
const kStderrLogName = 'tailnet-core.stderr.log';

@immutable
class CoreExecutableResolution {
  const CoreExecutableResolution.found(String this.path) : error = null;

  const CoreExecutableResolution.missing(String this.error) : path = null;

  final String? path;
  final String? error;
}

CoreExecutableResolution resolveCoreExecutable({
  Map<String, String>? environment,
  String? resolvedExecutable,
  bool Function(String path)? exists,
}) {
  final env = environment ?? Platform.environment;
  final fileExists = exists ?? (String path) => File(path).existsSync();
  final override = env['TAILNET_CORE_PATH']?.trim();
  if (override != null && override.isNotEmpty && fileExists(override)) {
    return CoreExecutableResolution.found(override);
  }
  final rawExecutable = (resolvedExecutable ?? Platform.resolvedExecutable)
      .trim();
  final executable = rawExecutable.isEmpty ? '' : p.normalize(rawExecutable);
  final sibling = executable.isEmpty
      ? ''
      : p.join(p.dirname(executable), kCoreExecutableName);
  if (sibling.isNotEmpty && fileExists(sibling)) {
    return CoreExecutableResolution.found(sibling);
  }
  if (override != null && override.isNotEmpty) {
    return CoreExecutableResolution.missing(
      '找不到 tailnet-core.exe：TAILNET_CORE_PATH 指向的 $override 不存在，'
      '且同目录 $sibling 也不存在。',
    );
  }
  return CoreExecutableResolution.missing(
    '找不到 tailnet-core.exe：$sibling 不存在（可设置 TAILNET_CORE_PATH 指定路径）。',
  );
}

String? resolveCoreLauncher({
  required String coreExecutable,
  bool Function(String path)? exists,
}) {
  final core = coreExecutable.trim();
  if (core.isEmpty) {
    return null;
  }
  final fileExists = exists ?? (String path) => File(path).existsSync();
  final launcher = p.normalize(p.join(p.dirname(core), kCoreLauncherName));
  return fileExists(launcher) ? launcher : null;
}

String generateControlToken({Random? random}) {
  final source = random ?? Random.secure();
  final bytes = List<int>.generate(32, (_) => source.nextInt(256));
  final buffer = StringBuffer();
  for (final byte in bytes) {
    buffer.write(byte.toRadixString(16).padLeft(2, '0'));
  }
  return buffer.toString();
}

Future<String> resolveDataDir({
  Map<String, String>? environment,
  Future<String> Function()? applicationSupportDirectory,
}) async {
  final env = environment ?? Platform.environment;
  final override = env['TAILNET_DATA_DIR']?.trim();
  if (override != null && override.isNotEmpty) {
    return override;
  }
  final appData = env['APPDATA']?.trim();
  if (appData != null && appData.isNotEmpty) {
    return p.join(appData, 'tailnet');
  }
  if (applicationSupportDirectory != null) {
    return applicationSupportDirectory();
  }
  final directory = await getApplicationSupportDirectory();
  return directory.path;
}

@immutable
class SidecarReady {
  const SidecarReady({required this.control, required this.proxy});

  final String control;
  final String proxy;

  static SidecarReady? tryParseLine(String line) {
    if (!line.startsWith(kReadyPrefix)) {
      return null;
    }
    final payload = line.substring(kReadyPrefix.length).trim();
    Object? decoded;
    try {
      decoded = jsonDecode(payload);
    } on FormatException {
      throw const FormatException('READY 行的 JSON 无效');
    }
    if (decoded is! Map) {
      throw const FormatException('READY 行不是 JSON 对象');
    }
    final control = decoded['control'];
    final proxy = decoded['proxy'];
    if (control is! String ||
        control.trim().isEmpty ||
        proxy is! String ||
        proxy.trim().isEmpty) {
      throw const FormatException('READY 行缺少 control 或 proxy');
    }
    try {
      parseLoopbackHttpUri(control, name: 'control');
      parseLoopbackHttpUri(proxy, name: 'proxy');
    } on ArgumentError {
      throw const FormatException('READY 行的 control 与 proxy 必须是环回地址');
    }
    return SidecarReady(control: control.trim(), proxy: proxy.trim());
  }
}

class SidecarStartException implements Exception {
  const SidecarStartException(
    this.message, {
    this.stderrTail = '',
    this.logPath,
  });

  final String message;
  final String stderrTail;
  final String? logPath;

  @override
  String toString() => message;
}

abstract interface class SidecarProcess {
  Stream<List<int>> get stdout;

  Stream<List<int>> get stderr;

  Future<int> get exitCode;

  int get pid;

  bool kill([ProcessSignal signal = ProcessSignal.sigterm]);
}

class IoSidecarProcess implements SidecarProcess {
  IoSidecarProcess(this._process);

  final Process _process;

  @override
  Stream<List<int>> get stdout => _process.stdout;

  @override
  Stream<List<int>> get stderr => _process.stderr;

  @override
  Future<int> get exitCode => _process.exitCode;

  @override
  int get pid => _process.pid;

  @override
  bool kill([ProcessSignal signal = ProcessSignal.sigterm]) =>
      _process.kill(signal);
}

typedef SidecarProcessStarter = Future<SidecarProcess> Function(
  String executable,
  List<String> arguments,
  Map<String, String> environment,
);

Future<SidecarProcess> startIoProcess(
  String executable,
  List<String> arguments,
  Map<String, String> environment,
) async {
  final process = await Process.start(
    executable,
    arguments,
    environment: environment,
    runInShell: false,
  );
  return IoSidecarProcess(process);
}

class Sidecar {
  Sidecar({
    String? executable,
    String? token,
    Map<String, String>? environment,
    String? resolvedExecutable,
    bool Function(String path)? exists,
    Future<String> Function()? dataDirResolver,
    String? dataDir,
    SidecarProcessStarter? processStarter,
    this.readyTimeout = kDefaultReadyTimeout,
    this.shutdownTimeout = kDefaultShutdownTimeout,
    HttpClient? httpClient,
  }) : _executable = executable,
       token = token ?? generateControlToken(),
       _environment = environment,
       _resolvedExecutable = resolvedExecutable,
       _exists = exists,
       _dataDirResolver = dataDirResolver,
       _dataDir = dataDir,
       _processStarter = processStarter ?? startIoProcess,
       _httpClient = httpClient;

  final String token;
  final Duration readyTimeout;
  final Duration shutdownTimeout;
  final String? _executable;
  final Map<String, String>? _environment;
  final String? _resolvedExecutable;
  final bool Function(String path)? _exists;
  final Future<String> Function()? _dataDirResolver;
  final String? _dataDir;
  final SidecarProcessStarter _processStarter;
  final HttpClient? _httpClient;

  SidecarProcess? _process;
  int? _exitCode;
  String? _controlAddress;
  String? _proxyAddress;
  String? _stderrLogPath;
  RandomAccessFile? _logFile;
  Future<void> _logChain = Future<void>.value();
  StringBuffer _stderrTail = StringBuffer();
  final Completer<int> _exited = Completer<int>();
  Future<void>? _stopFuture;

  String? get controlAddress => _controlAddress;

  String? get proxyAddress => _proxyAddress;

  String? get stderrLogPath => _stderrLogPath;

  int? get pid => _process?.pid;

  int? get exitCode => _exitCode;

  bool get isRunning => _process != null && _exitCode == null;

  @visibleForTesting
  Future<void> flushLog() => _logChain;

  String get _stderrTailValue => _stderrTail.toString();

  String _formatDuration(Duration duration) {
    if (duration.inSeconds > 0) {
      return '${duration.inSeconds} 秒';
    }
    return '${duration.inMilliseconds} 毫秒';
  }

  Future<void> _prepareLog() async {
    try {
      final dir = _dataDir ?? await (_dataDirResolver ?? resolveDataDir)();
      await Directory(dir).create(recursive: true);
      final logPath = p.join(dir, kStderrLogName);
      _logFile = await File(logPath).open(mode: FileMode.write);
      _stderrLogPath = logPath;
    } catch (_) {
      _logFile = null;
    }
  }

  void _logStderr(String line) {
    _stderrTail.write('$line\n');
    if (_stderrTail.length > kStderrTailLimit) {
      final text = _stderrTail.toString();
      _stderrTail = StringBuffer(
        text.substring(text.length - kStderrTailLimit),
      );
    }
    _logChain = _logChain.then((_) async {
      final file = _logFile;
      if (file == null) {
        return;
      }
      try {
        await file.writeString('$line\n');
      } catch (_) {}
    });
  }

  Future<void> _closeLog() async {
    try {
      await _logChain;
    } catch (_) {}
    final file = _logFile;
    _logFile = null;
    if (file != null) {
      try {
        await file.close();
      } catch (_) {}
    }
  }

  String _resolveExecutable() {
    final explicit = _executable?.trim();
    if (explicit != null) {
      final exists = _exists ?? (String path) => File(path).existsSync();
      if (explicit.isEmpty || !exists(explicit)) {
        throw SidecarStartException(
          '找不到 tailnet-core.exe：$explicit 不存在（可设置 TAILNET_CORE_PATH 指定路径）。',
          logPath: _stderrLogPath,
        );
      }
      return resolveCoreLauncher(coreExecutable: explicit, exists: exists) ??
          explicit;
    }
    final resolution = resolveCoreExecutable(
      environment: _environment,
      resolvedExecutable: _resolvedExecutable,
      exists: _exists,
    );
    final path = resolution.path;
    if (path == null) {
      throw SidecarStartException(
        resolution.error ?? '找不到 tailnet-core.exe',
        logPath: _stderrLogPath,
      );
    }
    return resolveCoreLauncher(coreExecutable: path, exists: _exists) ?? path;
  }

  Future<SidecarReady> start() async {
    if (_process != null) {
      throw StateError('Sidecar 已经启动');
    }
    await _prepareLog();
    final String executable;
    try {
      executable = _resolveExecutable();
    } on SidecarStartException {
      await _closeLog();
      rethrow;
    }

    final baseEnvironment = _environment ?? Platform.environment;
    final environment = <String, String>{
      ...baseEnvironment,
      'TAILNET_CONTROL_TOKEN': token,
    };
    final SidecarProcess process;
    try {
      process = await _processStarter(executable, const [
        '--control-listen',
        '127.0.0.1:0',
      ], environment);
    } catch (error) {
      final detail = error is ProcessException ? error.message : '$error';
      final message = '启动 tailnet-core 失败：$detail（$executable）';
      _logStderr(message);
      await _closeLog();
      throw SidecarStartException(
        message,
        stderrTail: _stderrTailValue,
        logPath: _stderrLogPath,
      );
    }
    _process = process;
    final readyCompleter = Completer<SidecarReady>();
    var abandoned = false;

    unawaited(
      process.exitCode.then((code) {
        _exitCode = code;
        if (!_exited.isCompleted) {
          _exited.complete(code);
        }
        if (!abandoned && !readyCompleter.isCompleted) {
          readyCompleter.completeError(
            SidecarStartException(
              'tailnet-core 在就绪前退出（退出码 $code）',
              stderrTail: _stderrTailValue,
              logPath: _stderrLogPath,
            ),
          );
        }
      }, onError: (Object _) {}),
    );

    process.stdout
        .transform(const Utf8Decoder(allowMalformed: true))
        .transform(const LineSplitter())
        .listen((line) {
          if (abandoned || readyCompleter.isCompleted) {
            return;
          }
          try {
            final ready = SidecarReady.tryParseLine(line);
            if (ready != null) {
              readyCompleter.complete(ready);
            }
          } on FormatException catch (error) {
            readyCompleter.completeError(
              SidecarStartException(
                'tailnet-core 输出了无效的 READY 行：${error.message}',
                stderrTail: _stderrTailValue,
                logPath: _stderrLogPath,
              ),
            );
          }
        }, onError: (Object _) {});

    process.stderr
        .transform(const Utf8Decoder(allowMalformed: true))
        .transform(const LineSplitter())
        .listen(
          _logStderr,
          onError: (Object error) {
            _logStderr('stderr 读取失败：$error');
          },
        );

    try {
      final ready = await readyCompleter.future.timeout(
        readyTimeout,
        onTimeout: () {
          abandoned = true;
          final message =
              '等待 tailnet-core 就绪超时（${_formatDuration(readyTimeout)}）';
          _logStderr('$message，终止进程（pid ${process.pid}）');
          if (_exitCode == null) {
            process.kill();
          }
          throw SidecarStartException(
            message,
            stderrTail: _stderrTailValue,
            logPath: _stderrLogPath,
          );
        },
      );
      _controlAddress = ready.control;
      _proxyAddress = ready.proxy;
      return ready;
    } on SidecarStartException {
      abandoned = true;
      if (_exitCode == null) {
        process.kill();
      }
      await _closeLog();
      rethrow;
    } catch (error) {
      abandoned = true;
      if (_exitCode == null) {
        process.kill();
      }
      final message = 'tailnet-core 启动失败：$error';
      _logStderr(message);
      await _closeLog();
      throw SidecarStartException(
        message,
        stderrTail: _stderrTailValue,
        logPath: _stderrLogPath,
      );
    }
  }

  Future<void> _postShutdown(String control) async {
    final trimmed = control.trim();
    final Uri uri;
    try {
      uri = parseLoopbackHttpUri(trimmed, name: 'control');
    } on ArgumentError {
      return;
    }
    final client = _httpClient ?? HttpClient();
    forceDirectConnections(client);
    final timeout = shutdownTimeout < const Duration(seconds: 1)
        ? shutdownTimeout
        : const Duration(seconds: 1);
    try {
      final requestFuture = () async {
        final request = await client.postUrl(
          uri.replace(path: '/api/shutdown'),
        );
        request.headers.set(HttpHeaders.authorizationHeader, 'Bearer $token');
        final response = await request.close();
        await response.drain<void>();
      }();
      await requestFuture.timeout(timeout);
    } finally {
      if (_httpClient == null) {
        client.close(force: true);
      }
    }
  }

  Future<void> stop() => _stopFuture ??= _doStop();

  Future<void> _doStop() async {
    final process = _process;
    if (process == null) {
      await _closeLog();
      return;
    }
    final control = _controlAddress;
    if (control != null && control.isNotEmpty && _exitCode == null) {
      try {
        await _postShutdown(control);
      } catch (_) {}
    }
    if (_exitCode == null) {
      try {
        await _exited.future.timeout(shutdownTimeout);
      } on TimeoutException {
        if (_exitCode == null) {
          final pid = process.pid;
          final killed = process.kill();
          _logStderr(
            'tailnet-core（pid $pid）未在 ${_formatDuration(shutdownTimeout)}内退出，'
            '已强制结束（kill=$killed）',
          );
          try {
            await _exited.future.timeout(const Duration(seconds: 2));
          } on TimeoutException {
            // The process handle is gone after kill; nothing else to wait for.
          }
        }
      }
    }
    await _closeLog();
  }
}
