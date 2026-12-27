import 'dart:math' as math;
import 'dart:ui' show Rect, Size;

import 'package:tailnet/src/models/preferences.dart';

const Size kMinimumWindowSize = Size(920, 640);
const Size kDefaultWindowSize = Size(1040, 720);

Rect pickWorkArea(
  WindowGeometry geometry,
  List<Rect> workAreas, {
  required Rect primaryWorkArea,
}) {
  if (workAreas.isEmpty) {
    return primaryWorkArea;
  }
  final window = geometry.rect;
  Rect? best;
  var bestArea = 0.0;
  for (final area in workAreas) {
    final intersection = window.intersect(area);
    final areaValue = intersection.width <= 0 || intersection.height <= 0
        ? 0.0
        : intersection.width * intersection.height;
    if (areaValue > bestArea) {
      bestArea = areaValue;
      best = area;
    }
  }
  if (best != null) {
    return best;
  }
  var nearest = workAreas.first;
  var nearestDistance = double.infinity;
  final center = window.center;
  for (final area in workAreas) {
    final distance = (center - area.center).distanceSquared;
    if (distance < nearestDistance) {
      nearestDistance = distance;
      nearest = area;
    }
  }
  return nearest;
}

WindowGeometry clampWindowGeometry(
  WindowGeometry geometry,
  Rect workArea, {
  Size minimumSize = kMinimumWindowSize,
}) {
  final maxWidth = workArea.width > 0 ? workArea.width : geometry.width;
  final maxHeight = workArea.height > 0 ? workArea.height : geometry.height;
  final minWidth = math.min(minimumSize.width, maxWidth);
  final minHeight = math.min(minimumSize.height, maxHeight);
  final width = geometry.width
      .clamp(minWidth, math.max(minWidth, maxWidth))
      .toDouble();
  final height = geometry.height
      .clamp(minHeight, math.max(minHeight, maxHeight))
      .toDouble();
  final maxX = workArea.right - width;
  final maxY = workArea.bottom - height;
  final x = width >= maxWidth
      ? workArea.left
      : geometry.x
            .clamp(workArea.left, math.max(workArea.left, maxX))
            .toDouble();
  final y = height >= maxHeight
      ? workArea.top
      : geometry.y.clamp(workArea.top, math.max(workArea.top, maxY)).toDouble();
  return WindowGeometry(x: x, y: y, width: width, height: height);
}

WindowGeometry clampGeometryToWorkAreas(
  WindowGeometry geometry,
  List<Rect> workAreas, {
  required Rect primaryWorkArea,
  Size minimumSize = kMinimumWindowSize,
}) {
  final target = pickWorkArea(
    geometry,
    workAreas,
    primaryWorkArea: primaryWorkArea,
  );
  return clampWindowGeometry(geometry, target, minimumSize: minimumSize);
}
