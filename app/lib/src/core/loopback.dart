import 'dart:io';

bool isLoopbackHost(String host) {
  final normalized = host.trim().toLowerCase();
  return normalized == '127.0.0.1' ||
      normalized == 'localhost' ||
      normalized == '::1' ||
      normalized == '[::1]';
}

Uri parseLoopbackHttpUri(String address, {String name = 'controlAddress'}) {
  final trimmed = address.trim();
  if (trimmed.isEmpty) {
    throw ArgumentError.value(address, name, '控制地址为空');
  }
  final uri = Uri.tryParse(
    trimmed.contains('://') ? trimmed : 'http://$trimmed',
  );
  if (uri == null ||
      uri.scheme != 'http' ||
      uri.host.isEmpty ||
      uri.userInfo.isNotEmpty) {
    throw ArgumentError.value(address, name, '无效的控制地址');
  }
  if (!isLoopbackHost(uri.host)) {
    throw ArgumentError.value(address, name, '控制地址必须是环回地址');
  }
  return uri;
}

void forceDirectConnections(HttpClient client) {
  client.findProxy = (_) => 'DIRECT';
}
