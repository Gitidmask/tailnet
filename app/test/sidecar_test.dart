import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;
import 'package:tailnet/src/core/sidecar.dart';

void main() {
  group('resolveCoreExecutable', () {
    test('prefers an existing TAILNET_CORE_PATH override', () {
      final result = resolveCoreExecutable(
        environment: const {'TAILNET_CORE_PATH': 'D:/custom/tailnet-core.exe'},
        resolvedExecutable: 'D:/app/tailnet.exe',
        exists: (path) => path == 'D:/custom/tailnet-core.exe',
      );

      expect(result.path, 'D:/custom/tailnet-core.exe');
      expect(result.error, isNull);
    });

    test('falls back to the sibling when the override is missing', () {
      final sibling = p.normalize('D:/app/tailnet-core.exe');
      final result = resolveCoreExecutable(
        environment: const {'TAILNET_CORE_PATH': 'D:/custom/missing.exe'},
        resolvedExecutable: 'D:/app/tailnet.exe',
        exists: (path) => path == sibling,
      );

      expect(result.path, sibling);
      expect(result.error, isNull);
    });

    test('uses the executable sibling without an override', () {
      final sibling = p.normalize('C:/Program Files/tailnet/tailnet-core.exe');
      final result = resolveCoreExecutable(
        environment: const {},
        resolvedExecutable: 'C:/Program Files/tailnet/tailnet.exe',
        exists: (path) => path == sibling,
      );

      expect(result.path, sibling);
    });

    test('reports a clear error when neither path exists', () {
      final result = resolveCoreExecutable(
        environment: const {'TAILNET_CORE_PATH': 'D:/custom/missing.exe'},
        resolvedExecutable: 'D:/app/tailnet.exe',
        exists: (_) => false,
      );

      expect(result.path, isNull);
      expect(result.error, contains('tailnet-core.exe'));
      expect(result.error, contains('TAILNET_CORE_PATH'));
      expect(result.error, contains(p.normalize('D:/app/tailnet-core.exe')));
    });
  });

  group('generateControlToken', () {
    test('produces 32 random bytes as lowercase hex', () {
      final token = generateControlToken();

      expect(token, matches(RegExp(r'^[0-9a-f]{64}$')));
      expect(generateControlToken(), isNot(token));
    });

    test('is deterministic with an injected random source', () {
      final token = generateControlToken(random: _SequenceRandom());

      expect(
        token,
        '000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f',
      );
    });
  });

  group('SidecarReady.tryParseLine', () {
    test('parses a TAILNET_READY line', () {
      final ready = SidecarReady.tryParseLine(
        'TAILNET_READY {"control":"127.0.0.1:54321","proxy":"127.0.0.1:7891"}',
      );

      expect(ready, isNotNull);
      expect(ready!.control, '127.0.0.1:54321');
      expect(ready.proxy, '127.0.0.1:7891');
    });

    test('rejects non-loopback control and proxy addresses', () {
      expect(
        () => SidecarReady.tryParseLine(
          'TAILNET_READY {"control":"192.168.1.20:12345","proxy":"127.0.0.1:7891"}',
        ),
        throwsFormatException,
      );
      expect(
        () => SidecarReady.tryParseLine(
          'TAILNET_READY {"control":"127.0.0.1:12345","proxy":"192.168.1.20:7891"}',
        ),
        throwsFormatException,
      );
    });

    test('ignores lines without the READY prefix', () {
      expect(SidecarReady.tryParseLine('some log'), isNull);
      expect(SidecarReady.tryParseLine('TAILNET_READYNOTJSON'), isNull);
      expect(SidecarReady.tryParseLine(''), isNull);
    });

    test('rejects malformed JSON and missing fields', () {
      expect(
        () => SidecarReady.tryParseLine('TAILNET_READY {oops'),
        throwsA(isA<FormatException>()),
      );
      expect(
        () => SidecarReady.tryParseLine('TAILNET_READY {"control":"x"}'),
        throwsA(isA<FormatException>()),
      );
      expect(
        () => SidecarReady.tryParseLine('TAILNET_READY ["x"]'),
        throwsA(isA<FormatException>()),
      );
    });
  });

  group('resolveDataDir', () {
    test('prefers TAILNET_DATA_DIR', () async {
      final dir = await resolveDataDir(
        environment: const {'TAILNET_DATA_DIR': 'D:/custom-data'},
      );
      expect(dir, 'D:/custom-data');
    });

    test('uses %APPDATA%\\tailnet on Windows environments', () async {
      final dir = await resolveDataDir(
        environment: const {'APPDATA': r'C:\Users\test\AppData\Roaming'},
      );
      expect(dir, isNot(contains('custom-data')));
      expect(dir.toLowerCase(), endsWith(r'tailnet'));
      expect(dir, contains('AppData'));
      expect(dir, contains(r'Roaming'));
    });

    test('falls back to the application support directory', () async {
      final dir = await resolveDataDir(
        environment: const {},
        applicationSupportDirectory: () async => '/fallback/support',
      );
      expect(dir, '/fallback/support');
    });
  });

  group('Sidecar.start', () {
    late Directory tempDir;

    setUp(() async {
      tempDir = await Directory.systemTemp.createTemp('tailnet-sidecar-test-');
    });

    tearDown(() async {
      if (tempDir.existsSync()) {
        await tempDir.delete(recursive: true);
      }
    });

    test('starts the process with token env and parses READY', () async {
      final fake = FakeSidecarProcess();
      String? capturedExecutable;
      List<String>? capturedArguments;
      Map<String, String>? capturedEnvironment;
      final sidecar = Sidecar(
        executable: 'D:/app/tailnet-core.exe',
        exists: (path) => path == 'D:/app/tailnet-core.exe',
        environment: {
          'TAILNET_DATA_DIR': tempDir.path,
          'TAILNET_CONTROL_TOKEN': 'stale',
          'PATH': '',
        },
        processStarter: (executable, arguments, environment) async {
          capturedExecutable = executable;
          capturedArguments = arguments;
          capturedEnvironment = environment;
          return fake;
        },
      );

      final startFuture = sidecar.start();
      await Future<void>.delayed(const Duration(milliseconds: 5));
      fake.emitStderr('starting tsnet');
      fake.emitStdout(
        'TAILNET_READY {"control":"127.0.0.1:54321","proxy":"127.0.0.1:7891"}',
      );
      final ready = await startFuture;

      expect(ready.control, '127.0.0.1:54321');
      expect(ready.proxy, '127.0.0.1:7891');
      expect(sidecar.controlAddress, '127.0.0.1:54321');
      expect(sidecar.proxyAddress, '127.0.0.1:7891');
      expect(capturedExecutable, 'D:/app/tailnet-core.exe');
      expect(capturedArguments, ['--control-listen', '127.0.0.1:0']);
      expect(capturedEnvironment!['TAILNET_CONTROL_TOKEN'], sidecar.token);
      expect(sidecar.token, matches(RegExp(r'^[0-9a-f]{64}$')));
      expect(sidecar.stderrLogPath, endsWith('tailnet-core.stderr.log'));

      await sidecar.flushLog();
      final logFile = File(sidecar.stderrLogPath!);
      expect(logFile.existsSync(), isTrue);
      expect(logFile.readAsStringSync(), contains('starting tsnet'));
      expect(logFile.readAsStringSync(), isNot(contains('stale')));

      await sidecar.stop();
    });

    test('prefers the sibling launcher executable when present', () async {
      final fake = FakeSidecarProcess();
      String? capturedExecutable;
      final launcher = p.normalize('D:/app/tailnet-core-launcher.exe');
      final sidecar = Sidecar(
        executable: 'D:/app/tailnet-core.exe',
        exists: (_) => true,
        environment: {'TAILNET_DATA_DIR': tempDir.path},
        processStarter: (executable, arguments, environment) async {
          capturedExecutable = executable;
          return fake;
        },
      );

      final startFuture = sidecar.start();
      await Future<void>.delayed(const Duration(milliseconds: 5));
      fake.emitStdout(
        'TAILNET_READY {"control":"127.0.0.1:54321","proxy":"127.0.0.1:7891"}',
      );
      await startFuture;

      expect(capturedExecutable, launcher);
      await sidecar.stop();
    });

    test('ignores non-READY stdout lines before the READY line', () async {
      final fake = FakeSidecarProcess();
      final sidecar = Sidecar(
        executable: 'D:/app/tailnet-core.exe',
        exists: (path) => path == 'D:/app/tailnet-core.exe',
        environment: {'TAILNET_DATA_DIR': tempDir.path},
        processStarter: (executable, arguments, environment) async => fake,
      );

      final startFuture = sidecar.start();
      await Future<void>.delayed(const Duration(milliseconds: 5));
      fake.emitStdout('log line');
      fake.emitStdout(
        'TAILNET_READY {"control":"127.0.0.1:1111","proxy":"127.0.0.1:2222"}',
      );
      final ready = await startFuture;

      expect(ready.control, '127.0.0.1:1111');
      expect(ready.proxy, '127.0.0.1:2222');
      await sidecar.stop();
    });

    test('times out with stderr tail and kills the process', () async {
      final fake = FakeSidecarProcess()..ignoreShutdown = true;
      final sidecar = Sidecar(
        executable: 'D:/app/tailnet-core.exe',
        exists: (_) => true,
        environment: {'TAILNET_DATA_DIR': tempDir.path},
        readyTimeout: const Duration(milliseconds: 60),
        shutdownTimeout: const Duration(milliseconds: 20),
        processStarter: (executable, arguments, environment) async => fake,
      );

      final startFuture = sidecar.start();
      await Future<void>.delayed(const Duration(milliseconds: 10));
      fake.emitStderr('bind interface failed');

      await expectLater(
        startFuture,
        throwsA(
          isA<SidecarStartException>()
              .having((error) => error.message, 'message', contains('超时'))
              .having(
                (error) => error.stderrTail,
                'stderrTail',
                contains('bind interface failed'),
              )
              .having(
                (error) => error.logPath,
                'logPath',
                endsWith('tailnet-core.stderr.log'),
              ),
        ),
      );
      expect(fake.killed, isTrue);
    });

    test('reports an early exit with stderr tail', () async {
      final fake = FakeSidecarProcess();
      final sidecar = Sidecar(
        executable: 'D:/app/tailnet-core.exe',
        exists: (_) => true,
        environment: {'TAILNET_DATA_DIR': tempDir.path},
        processStarter: (executable, arguments, environment) async => fake,
      );

      final startFuture = sidecar.start();
      await Future<void>.delayed(const Duration(milliseconds: 5));
      fake.emitStderr('fatal: bad config');
      fake.exitCompleter.complete(2);

      await expectLater(
        startFuture,
        throwsA(
          isA<SidecarStartException>()
              .having((error) => error.message, 'message', contains('退出'))
              .having((error) => error.message, 'message', contains('2'))
              .having(
                (error) => error.stderrTail,
                'stderrTail',
                contains('fatal: bad config'),
              ),
        ),
      );
    });

    test('reports process start failures with the executable path', () async {
      final sidecar = Sidecar(
        executable: 'D:/app/tailnet-core.exe',
        exists: (path) => path == 'D:/app/tailnet-core.exe',
        environment: {'TAILNET_DATA_DIR': tempDir.path},
        processStarter: (executable, arguments, environment) async {
          throw ProcessException(executable, arguments, '拒绝访问', 2);
        },
      );

      await expectLater(
        sidecar.start(),
        throwsA(
          isA<SidecarStartException>()
              .having((error) => error.message, 'message', contains('启动'))
              .having(
                (error) => error.message,
                'message',
                contains('D:/app/tailnet-core.exe'),
              ),
        ),
      );
    });

    test('reports a missing executable before starting anything', () async {
      var started = false;
      final sidecar = Sidecar(
        executable: 'D:/missing/tailnet-core.exe',
        exists: (_) => false,
        environment: {'TAILNET_DATA_DIR': tempDir.path},
        processStarter: (executable, arguments, environment) async {
          started = true;
          return FakeSidecarProcess();
        },
      );

      await expectLater(
        sidecar.start(),
        throwsA(
          isA<SidecarStartException>().having(
            (error) => error.message,
            'message',
            contains('找不到 tailnet-core.exe'),
          ),
        ),
      );
      expect(started, isFalse);
    });
  });

  group('Sidecar.stop', () {
    late Directory tempDir;
    late HttpServer server;
    final shutdownRequests = <String>[];

    setUp(() async {
      tempDir = await Directory.systemTemp.createTemp('tailnet-stop-test-');
      shutdownRequests.clear();
      server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    });

    tearDown(() async {
      await server.close(force: true);
      if (tempDir.existsSync()) {
        await tempDir.delete(recursive: true);
      }
    });

    Future<(Sidecar, FakeSidecarProcess)> startedSidecar({
      required bool ignoreShutdown,
      Duration shutdownTimeout = const Duration(seconds: 1),
    }) async {
      final fake = FakeSidecarProcess()..ignoreShutdown = ignoreShutdown;
      late Sidecar sidecar;
      server.listen((request) async {
        shutdownRequests.add(
          '${request.method} ${request.uri.path} '
          '${request.headers.value(HttpHeaders.authorizationHeader)}',
        );
        request.response.headers.contentType = ContentType.json;
        request.response.write('{"ok":true}');
        await request.response.close();
        if (!ignoreShutdown && !fake.exitCompleter.isCompleted) {
          fake.exitCompleter.complete(0);
        }
      });
      sidecar = Sidecar(
        executable: 'D:/app/tailnet-core.exe',
        exists: (path) => path == 'D:/app/tailnet-core.exe',
        environment: {'TAILNET_DATA_DIR': tempDir.path},
        shutdownTimeout: shutdownTimeout,
        processStarter: (executable, arguments, environment) async => fake,
      );
      final startFuture = sidecar.start();
      await Future<void>.delayed(const Duration(milliseconds: 5));
      fake.emitStdout(
        'TAILNET_READY {"control":"127.0.0.1:${server.port}","proxy":"127.0.0.1:7891"}',
      );
      await startFuture;
      return (sidecar, fake);
    }

    test('posts shutdown with bearer token and waits for exit', () async {
      final (sidecar, fake) = await startedSidecar(ignoreShutdown: false);

      await sidecar.stop();
      await sidecar.stop();

      expect(shutdownRequests, ['POST /api/shutdown Bearer ${sidecar.token}']);
      expect(fake.killed, isFalse);
    });

    test('shutdown bypasses environment proxy', () async {
      final (sidecar, fake) = await startedSidecar(ignoreShutdown: false);

      await HttpOverrides.runZoned(
        () => sidecar.stop(),
        findProxyFromEnvironment: (uri, environment) => 'PROXY 127.0.0.1:1',
      );

      expect(shutdownRequests, ['POST /api/shutdown Bearer ${sidecar.token}']);
      expect(fake.killed, isFalse);
    });

    test('kills and logs the pid when the process does not exit', () async {
      final (sidecar, fake) = await startedSidecar(
        ignoreShutdown: true,
        shutdownTimeout: const Duration(milliseconds: 40),
      );

      await sidecar.stop();

      expect(shutdownRequests, hasLength(1));
      expect(fake.killed, isTrue);
      final log = File(sidecar.stderrLogPath!).readAsStringSync();
      expect(log, contains('pid ${fake.pid}'));
      expect(log, contains('强制'));
    });

    test('kills the process when shutdown cannot be reached', () async {
      await server.close(force: true);
      final fake = FakeSidecarProcess()..ignoreShutdown = true;
      final sidecar = Sidecar(
        executable: 'D:/app/tailnet-core.exe',
        exists: (path) => path == 'D:/app/tailnet-core.exe',
        environment: {'TAILNET_DATA_DIR': tempDir.path},
        shutdownTimeout: const Duration(milliseconds: 50),
        processStarter: (executable, arguments, environment) async => fake,
      );
      final probe = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final deadPort = probe.port;
      await probe.close(force: true);

      final startFuture = sidecar.start();
      await Future<void>.delayed(const Duration(milliseconds: 5));
      fake.emitStdout(
        'TAILNET_READY {"control":"127.0.0.1:$deadPort","proxy":"127.0.0.1:7891"}',
      );
      await startFuture;

      await sidecar.stop();

      expect(fake.killed, isTrue);
    });
  });
}

class _SequenceRandom implements Random {
  var _next = 0;

  @override
  int nextInt(int max) {
    if (_next > 255) {
      return 0;
    }
    return _next++;
  }

  @override
  bool nextBool() => false;

  @override
  double nextDouble() => 0;
}

class FakeSidecarProcess implements SidecarProcess {
  final StreamController<List<int>> _stdout = StreamController<List<int>>();
  final StreamController<List<int>> _stderr = StreamController<List<int>>();
  final Completer<int> exitCompleter = Completer<int>();

  bool killed = false;
  bool ignoreShutdown = false;

  @override
  int get pid => 4242;

  @override
  Stream<List<int>> get stdout => _stdout.stream;

  @override
  Stream<List<int>> get stderr => _stderr.stream;

  @override
  Future<int> get exitCode => exitCompleter.future;

  @override
  bool kill([ProcessSignal signal = ProcessSignal.sigterm]) {
    killed = true;
    if (!exitCompleter.isCompleted) {
      exitCompleter.complete(-9);
    }
    return true;
  }

  void emitStdout(String line) {
    _stdout.add(utf8.encode('$line\n'));
  }

  void emitStderr(String line) {
    _stderr.add(utf8.encode('$line\n'));
  }
}
