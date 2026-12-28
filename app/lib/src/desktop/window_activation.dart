import 'package:flutter/services.dart';

const windowActivationChannelName = 'tailnet/window';

void bindWindowActivationChannel({
  required Future<void> Function() onShow,
  MethodChannel channel = const MethodChannel(windowActivationChannelName),
}) {
  channel.setMethodCallHandler((call) async {
    switch (call.method) {
      case 'show':
        await onShow();
        return null;
      default:
        throw MissingPluginException(
          'Unsupported window activation method: ${call.method}',
        );
    }
  });
}
