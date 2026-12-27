import 'package:tailnet/src/core/api.dart';
import 'package:tailnet/src/core/sidecar.dart';

class SidecarSession {
  SidecarSession({
    required this.api,
    required this.stop,
    this.ready,
    this.logPath,
  });

  final TailnetApi api;
  final Future<void> Function() stop;
  final SidecarReady? ready;
  final String? logPath;
}

typedef SidecarSessionStarter = Future<SidecarSession> Function();

Future<SidecarSession> startRealSidecarSession() async {
  final sidecar = Sidecar();
  final ready = await sidecar.start();
  final api = HttpTailnetApi(
    controlAddress: ready.control,
    token: sidecar.token,
  );
  return SidecarSession(
    api: api,
    ready: ready,
    logPath: sidecar.stderrLogPath,
    stop: () async {
      api.close();
      await sidecar.stop();
    },
  );
}
