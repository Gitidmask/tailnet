import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:tailnet/src/desktop/window_activation.dart';
import 'package:tailnet/src/desktop/window_controller.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  const channel = MethodChannel('window_manager');
  const screenChannel = MethodChannel(
    'dev.leanflutter.plugins/screen_retriever',
  );
  late List<MethodCall> calls;
  const display = {
    'id': '1',
    'name': 'test',
    'size': {'width': 1920.0, 'height': 1080.0},
    'visiblePosition': {'dx': 0.0, 'dy': 0.0},
    'visibleSize': {'width': 1920.0, 'height': 1040.0},
    'scaleFactor': 1.0,
  };

  setUp(() {
    calls = [];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, (call) async {
          calls.add(call);
          switch (call.method) {
            case 'isMaximized':
            case 'isFullScreen':
            case 'isMinimized':
            case 'isSkipTaskbar':
              return false;
            case 'getBounds':
              return {'x': 0.0, 'y': 0.0, 'width': 920.0, 'height': 640.0};
            default:
              return true;
          }
        });
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(screenChannel, (call) async {
          return switch (call.method) {
            'getPrimaryDisplay' => display,
            'getAllDisplays' => {
              'displays': [display],
            },
            'getCursorScreenPoint' => {'dx': 10.0, 'dy': 10.0},
            _ => true,
          };
        });
  });

  tearDown(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, null);
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(screenChannel, null);
  });

  testWidgets('start minimized keeps the window hidden through first frame', (
    tester,
  ) async {
    final controller = await AppWindowController.initialize(
      startMinimized: true,
      closeToTray: true,
    );
    addTearDown(controller.dispose);

    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
    await tester.idle();

    expect(calls.where((call) => call.method == 'show'), isEmpty);
    expect(calls.where((call) => call.method == 'hide'), isNotEmpty);
    expect(controller.isVisible.value, isFalse);
  });

  testWidgets('explicit show before first frame overrides start minimized', (
    tester,
  ) async {
    final controller = await AppWindowController.initialize(
      startMinimized: true,
      closeToTray: true,
    );
    addTearDown(controller.dispose);

    await controller.show();
    expect(calls.where((call) => call.method == 'show'), hasLength(1));
    expect(controller.isVisible.value, isTrue);

    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
    await tester.idle();

    expect(calls.where((call) => call.method == 'hide'), isEmpty);
    expect(controller.isVisible.value, isTrue);
  });

  testWidgets('showing a hidden window restores taskbar and focus', (
    tester,
  ) async {
    final controller = await AppWindowController.initialize(closeToTray: true);
    addTearDown(controller.dispose);

    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
    await tester.idle();
    await controller.hideToTray();
    expect(controller.isVisible.value, isFalse);
    calls.clear();

    await controller.show();
    expect(
      calls.map((call) => call.method),
      containsAllInOrder(['setSkipTaskbar', 'show', 'focus']),
    );
    expect(controller.isVisible.value, isTrue);
  });

  testWidgets('normal start shows the window only after the first frame', (
    tester,
  ) async {
    final controller = await AppWindowController.initialize(closeToTray: true);
    addTearDown(controller.dispose);

    expect(calls.where((call) => call.method == 'show'), isEmpty);

    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
    await tester.idle();

    expect(calls.where((call) => call.method == 'show'), isNotEmpty);
    expect(controller.isVisible.value, isTrue);
  });

  testWidgets('window activation channel invokes show handler', (tester) async {
    const activationChannel = MethodChannel(windowActivationChannelName);
    var showCalls = 0;
    bindWindowActivationChannel(
      onShow: () async {
        showCalls++;
      },
    );
    addTearDown(() {
      activationChannel.setMethodCallHandler(null);
    });

    ByteData? reply;
    await tester.binding.defaultBinaryMessenger.handlePlatformMessage(
      windowActivationChannelName,
      const StandardMethodCodec().encodeMethodCall(const MethodCall('show')),
      (data) {
        reply = data;
      },
    );
    await tester.pump();

    expect(showCalls, 1);
    expect(reply, isNotNull);
    expect(const StandardMethodCodec().decodeEnvelope(reply!), isNull);
  });
}
