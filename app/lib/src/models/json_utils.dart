String stringValue(Object? value, [String fallback = '']) =>
    value is String ? value : fallback;

bool boolValue(Object? value, [bool fallback = false]) =>
    value is bool ? value : fallback;

int intValue(Object? value, [int fallback = 0]) =>
    value is num && value.isFinite ? value.toInt() : fallback;

List<String> stringListValue(Object? value) {
  if (value is! List) {
    return const [];
  }
  return [
    for (final item in value)
      if (item is String) item,
  ];
}

Map<String, Object?> mapValue(Object? value) {
  if (value is! Map) {
    return const {};
  }
  return {for (final entry in value.entries) entry.key.toString(): entry.value};
}

List<Map<String, Object?>> mapListValue(Object? value) {
  if (value is! List) {
    return const [];
  }
  return [
    for (final item in value)
      if (item is Map) mapValue(item),
  ];
}
