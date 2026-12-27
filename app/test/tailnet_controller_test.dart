import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:tailnet/src/core/api.dart';
import 'package:tailnet/src/core/sidecar.dart';
import 'package:tailnet/src/models/models.dart';
import 'package:tailnet/src/state/app_state.dart';
import 'package:tailnet/src/state/providers.dart';
import 'package:tailnet/src/state/tailnet_controller.dart';

import 'support/fake_tailnet_api.dart';

void main() {
  Future<void> flush([int times = 6]) async {
    for (var index = 0; index < times; index++) {
      await Future<void>.delayed(Duration.zero);
    }
  }

  ProviderContainer createContainer({
    required FakeTailnetApi api,
    SidecarSessionStarter? starter,
    Duration? pollInterval,
    void Function()? onStop,
  }) {
    final container = ProviderContainer(
      overrides: [
        sidecarStarterProvider.overrideWithValue(
          starter ??
              () async => SidecarSession(
                api: api,
                stop: () async {
                  api.close();
                  onStop?.call();
                },
              ),
        ),
        pollIntervalProvider.overrideWithValue(pollInterval),
      ],
    );
    addTearDown(container.dispose);
    return container;
  }

  group('bootstrap', () {
    test('loads settings, status and interfaces then becomes ready', () async {
      final api = FakeTailnetApi();
      final container = createContainer(api: api);

      final initial = container.read(tailnetControllerProvider);
      expect(initial.phase, AppPhase.starting);

      await flush();
      final state = container.read(tailnetControllerProvider);

      expect(state.phase, AppPhase.ready);
      expect(state.status?.state, CoreState.running);
      expect(state.settings?.config.interfaceName, 'WLAN');
      expect(state.interfaces, hasLength(3));
      expect(state.statusError, isNull);
      expect(api.fetchStatusCalls, 1);
      expect(api.fetchSettingsCalls, 1);
      expect(api.fetchInterfacesCalls, 1);
    });

    test('shows startup failure details and retries', () async {
      final api = FakeTailnetApi();
      var attempt = 0;
      final container = createContainer(
        api: api,
        starter: () async {
          attempt++;
          if (attempt == 1) {
            throw const SidecarStartException(
              '启动 tailnet-core 失败：未找到文件',
              stderrTail: 'boom',
              logPath: 'C:/data/tailnet-core.stderr.log',
            );
          }
          return SidecarSession(api: api, stop: () async {});
        },
      );

      container.read(tailnetControllerProvider);
      await flush();
      final failed = container.read(tailnetControllerProvider);

      expect(failed.phase, AppPhase.failed);
      expect(failed.startupError, contains('tailnet-core'));
      expect(failed.startupStderrTail, 'boom');
      expect(failed.startupLogPath, 'C:/data/tailnet-core.stderr.log');

      await container.read(tailnetControllerProvider.notifier).retryStartup();
      await flush();
      final recovered = container.read(tailnetControllerProvider);

      expect(attempt, 2);
      expect(recovered.phase, AppPhase.ready);
      expect(recovered.status?.state, CoreState.running);
    });

    test('keeps ready when the first status fetch fails', () async {
      final api = FakeTailnetApi()
        ..fetchStatusError = const ApiException('控制服务暂时不可用');
      final container = createContainer(api: api);

      container.read(tailnetControllerProvider);
      await flush();
      final state = container.read(tailnetControllerProvider);

      expect(state.phase, AppPhase.ready);
      expect(state.statusError, '控制服务暂时不可用');
      expect(state.settings?.config.interfaceName, 'WLAN');
    });

    test('loads health and tolerates a health endpoint failure', () async {
      final api = FakeTailnetApi(
        health: testHealth(
          version: '0.2.0',
          forwardsListening: 1,
          forwardsTotal: 2,
        ),
      );
      final container = createContainer(api: api);
      container.read(tailnetControllerProvider);
      await flush();

      var state = container.read(tailnetControllerProvider);
      expect(state.phase, AppPhase.ready);
      expect(state.health?.version, '0.2.0');
      expect(state.health?.forwardsListening, 1);
      expect(state.healthError, isNull);

      final failing = FakeTailnetApi()
        ..fetchHealthError = const ApiException('health unavailable');
      final failedHealth = createContainer(api: failing);
      failedHealth.read(tailnetControllerProvider);
      await flush();
      state = failedHealth.read(tailnetControllerProvider);
      expect(state.phase, AppPhase.ready);
      expect(state.health, isNull);
      expect(state.healthError, 'health unavailable');
      expect(state.status?.state, CoreState.running);
    });
  });

  group('polling', () {
    test('polls without overlapping requests and updates status', () async {
      final api = FakeTailnetApi()
        ..statusDelay = const Duration(milliseconds: 25);
      final container = createContainer(
        api: api,
        pollInterval: const Duration(milliseconds: 10),
      );

      container.read(tailnetControllerProvider);
      await flush();
      api.status = api.status.copyWith(
        state: CoreState.needsLogin,
        authUrl: 'https://login.tailscale.com/a/xyz',
      );
      await Future<void>.delayed(const Duration(milliseconds: 120));

      final state = container.read(tailnetControllerProvider);
      expect(api.fetchStatusCalls, greaterThanOrEqualTo(3));
      expect(api.maxConcurrentStatusCalls, 1);
      expect(state.status?.state, CoreState.needsLogin);
      expect(state.status?.authUrl, 'https://login.tailscale.com/a/xyz');
    });

    test('shows poll errors and clears them on the next success', () async {
      final api = FakeTailnetApi();
      final container = createContainer(
        api: api,
        pollInterval: const Duration(milliseconds: 15),
      );
      container.read(tailnetControllerProvider);
      await flush();

      api.fetchStatusError = const ApiException('控制服务已断开');
      await Future<void>.delayed(const Duration(milliseconds: 40));
      expect(container.read(tailnetControllerProvider).statusError, '控制服务已断开');

      api.fetchStatusError = null;
      api.status = api.status.copyWith(hostname: 'recovered-pc');
      await Future<void>.delayed(const Duration(milliseconds: 40));
      final state = container.read(tailnetControllerProvider);
      expect(state.statusError, isNull);
      expect(state.status?.hostname, 'recovered-pc');
    });

    test(
      'polling refreshes health and clears pending auth when running',
      () async {
        final api = FakeTailnetApi(
          status: testStatus(
            state: CoreState.needsLogin,
            backendState: 'NeedsLogin',
            online: false,
            proxyListening: false,
            authUrl: 'https://login.tailscale.com/a/pending',
            exitNode: 'nas',
          ),
        );
        final container = createContainer(
          api: api,
          pollInterval: const Duration(milliseconds: 15),
        );
        container.read(tailnetControllerProvider);
        await flush();
        expect(
          container.read(tailnetControllerProvider).status?.authUrl,
          'https://login.tailscale.com/a/pending',
        );

        api.status = testStatus(
          state: CoreState.running,
          authUrl: 'https://login.tailscale.com/a/stale',
          exitNode: 'nas',
        );
        api.health = testHealth(forwardsListening: 2, forwardsTotal: 3);
        await Future<void>.delayed(const Duration(milliseconds: 60));

        final state = container.read(tailnetControllerProvider);
        expect(state.status?.state, CoreState.running);
        expect(state.status?.authUrl, '');
        expect(state.status?.exitNode, 'nas');
        expect(state.health?.forwardsListening, 2);
        expect(api.fetchHealthCalls, greaterThanOrEqualTo(2));
      },
    );
  });

  group('actions', () {
    test('login and logout call the API and refresh status', () async {
      final api = FakeTailnetApi();
      final container = createContainer(api: api);
      container.read(tailnetControllerProvider);
      await flush();
      final controller = container.read(tailnetControllerProvider.notifier);
      final callsBefore = api.fetchStatusCalls;

      await controller.login();
      expect(api.loginCalls, 1);
      expect(api.fetchStatusCalls, callsBefore + 1);

      await controller.logout();
      expect(api.logoutCalls, 1);
      expect(api.fetchStatusCalls, callsBefore + 2);
    });

    test('setExitNode updates status and settings config', () async {
      final api = FakeTailnetApi();
      final container = createContainer(api: api);
      container.read(tailnetControllerProvider);
      await flush();
      final controller = container.read(tailnetControllerProvider.notifier);

      await controller.setExitNode('nas');

      expect(api.exitNodeCalls, ['nas']);
      final state = container.read(tailnetControllerProvider);
      expect(state.status?.config.exitNode, 'nas');
      expect(state.settings?.config.exitNode, 'nas');
      expect(state.status?.exitNode, 'nas');
      expect(api.fetchStatusCalls, 2);
    });

    test(
      'running status returned from settings clears stale authUrl',
      () async {
        final api = FakeTailnetApi(
          status: testStatus(
            state: CoreState.running,
            authUrl: 'https://login.tailscale.com/a/stale',
          ),
        );
        final container = createContainer(api: api);
        container.read(tailnetControllerProvider);
        await flush();
        final controller = container.read(tailnetControllerProvider.notifier);

        await controller.saveSettings({'allowPublic': true});

        final state = container.read(tailnetControllerProvider);
        expect(state.status?.config.allowPublic, isTrue);
        expect(state.status?.authUrl, '');
      },
    );

    test(
      'saveSettings applies the patch then refreshes settings and status',
      () async {
        final api = FakeTailnetApi();
        final container = createContainer(api: api);
        container.read(tailnetControllerProvider);
        await flush();
        final controller = container.read(tailnetControllerProvider.notifier);
        final statusCallsBefore = api.fetchStatusCalls;
        final settingsCallsBefore = api.fetchSettingsCalls;

        await controller.saveSettings({
          'interfaceName': 'Ethernet',
          'allowPublic': true,
        });

        expect(api.settingsPatches, [
          {'interfaceName': 'Ethernet', 'allowPublic': true},
        ]);
        expect(api.fetchSettingsCalls, settingsCallsBefore + 1);
        expect(api.fetchStatusCalls, statusCallsBefore + 1);
        final state = container.read(tailnetControllerProvider);
        expect(state.status?.config.interfaceName, 'Ethernet');
        expect(state.status?.config.allowPublic, isTrue);
        expect(state.settings?.config.interfaceName, 'Ethernet');
      },
    );

    test('saveSettings propagates API validation errors', () async {
      final api = FakeTailnetApi()
        ..updateSettingsError = const ApiException(
          'invalid listenAddr',
          statusCode: 400,
        );
      final container = createContainer(api: api);
      container.read(tailnetControllerProvider);
      await flush();
      final controller = container.read(tailnetControllerProvider.notifier);

      await expectLater(
        controller.saveSettings({'listenAddr': 'bad'}),
        throwsA(
          isA<ApiException>().having(
            (error) => error.message,
            'message',
            'invalid listenAddr',
          ),
        ),
      );
      expect(
        container.read(tailnetControllerProvider).status?.config.listenAddr,
        '127.0.0.1:7891',
      );
    });

    test('refreshInterfaces replaces the interface list', () async {
      final api = FakeTailnetApi();
      final container = createContainer(api: api);
      container.read(tailnetControllerProvider);
      await flush();
      api.interfaces = const [
        InterfaceInfo(name: 'Wi-Fi 2', index: 20, up: true),
      ];

      await container
          .read(tailnetControllerProvider.notifier)
          .refreshInterfaces();

      expect(
        container.read(tailnetControllerProvider).interfaces.single.name,
        'Wi-Fi 2',
      );
    });
  });

  group('lifecycle', () {
    test('shutdown stops the session and cancels polling', () async {
      var stops = 0;
      final api = FakeTailnetApi();
      final container = createContainer(
        api: api,
        pollInterval: const Duration(milliseconds: 10),
        onStop: () => stops++,
      );
      container.read(tailnetControllerProvider);
      await flush();

      await container.read(tailnetControllerProvider.notifier).shutdown();
      final callsAfterShutdown = api.fetchStatusCalls;
      await Future<void>.delayed(const Duration(milliseconds: 40));

      expect(stops, 1);
      expect(api.closeCalls, 1);
      expect(api.fetchStatusCalls, callsAfterShutdown);
    });

    test('provider dispose stops the session', () async {
      var stops = 0;
      final api = FakeTailnetApi();
      final container = ProviderContainer(
        overrides: [
          sidecarStarterProvider.overrideWithValue(
            () async => SidecarSession(api: api, stop: () async => stops++),
          ),
          pollIntervalProvider.overrideWithValue(null),
        ],
      );
      container.read(tailnetControllerProvider);
      await flush();

      container.dispose();
      await flush();

      expect(stops, 1);
    });
  });
}
