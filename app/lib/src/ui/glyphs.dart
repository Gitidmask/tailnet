import 'dart:math' as math;

import 'package:flutter/widgets.dart';
import 'package:prism_ui/icons/icons.dart';

abstract final class AppGlyphs {
  static const copy = Glyphs.copy;
  static const chevronForward = Glyphs.chevronForward;
  static const chevronDown = Glyphs.chevronDown;
  static const check = Glyphs.check;
  static const close = Glyphs.close;
  static const eye = Glyphs.eye;
  static const eyeOff = Glyphs.eyeOff;

  static const tailscale = Glyph([
    GlyphCircle(5.5, 8, 2.4),
    GlyphCircle(18.5, 8, 2.4),
    GlyphCircle(12, 18, 2.4),
    GlyphLink(Offset(5.5, 8), Offset(18.5, 8), 2.4),
    GlyphLink(Offset(5.5, 8), Offset(12, 18), 2.4),
    GlyphLink(Offset(18.5, 8), Offset(12, 18), 2.4),
  ]);

  static const clock = Glyph([
    GlyphCircle(12, 12, 8.8),
    GlyphPolyline([
      GlyphVertex(12, 7.2),
      GlyphVertex(12, 12, 0.6),
      GlyphVertex(15.2, 14),
    ], role: GlyphRole.detail),
  ]);

  static const dns = Glyph([
    GlyphBox(3.5, 3.5, 20.5, 10.5, 2.5),
    GlyphBox(3.5, 13.5, 20.5, 20.5, 2.5),
    GlyphCircle(7.2, 7, 1.1, role: GlyphRole.detail, solid: true),
    GlyphCircle(7.2, 17, 1.1, role: GlyphRole.detail, solid: true),
  ]);

  static const openExternal = Glyph([
    GlyphBox(3, 3, 21, 21, 3),
    GlyphPolyline([
      GlyphVertex(7.6, 16.4),
      GlyphVertex(16.4, 7.6),
    ], role: GlyphRole.detail),
    GlyphPolyline([
      GlyphVertex(11, 7.6),
      GlyphVertex(16.4, 7.6, 0.4),
      GlyphVertex(16.4, 13),
    ], role: GlyphRole.detail),
  ]);

  static const refresh = Glyph([
    GlyphArc(
      12,
      12,
      7.78,
      math.pi * 0.19,
      math.pi * 1.666,
      role: GlyphRole.line,
    ),
    GlyphPolyline([
      GlyphVertex(19, 5),
      GlyphVertex(19, 8.6, 0.4),
      GlyphVertex(15.4, 8.6),
    ], role: GlyphRole.line),
  ]);

  static const info = Glyph([
    GlyphCircle(12, 12, 8.8),
    GlyphCircle(12, 7.5, 1.4, role: GlyphRole.detail, solid: true),
    GlyphPolyline([
      GlyphVertex(12, 11.8),
      GlyphVertex(12, 16.7),
    ], role: GlyphRole.detail),
  ]);

  static const warning = Glyph([
    GlyphPolyline([
      GlyphVertex(12, 1.6, 3),
      GlyphVertex(21.9, 20.3, 2.5),
      GlyphVertex(2.1, 20.3, 2.5),
    ], closed: true),
    GlyphPolyline([
      GlyphVertex(12, 9),
      GlyphVertex(12, 12.1),
    ], role: GlyphRole.detail),
    GlyphCircle(12, 16.2, 1.4, role: GlyphRole.detail, solid: true),
  ]);

  static const error = Glyph([
    GlyphCircle(12, 12, 8.8),
    GlyphPolyline([
      GlyphVertex(12, 7.3),
      GlyphVertex(12, 12.2),
    ], role: GlyphRole.detail),
    GlyphCircle(12, 16.5, 1.4, role: GlyphRole.detail, solid: true),
  ]);

  static const link = Glyph([
    GlyphPath(
      'M11.01 8.46L14.55 4.93A3.2 3.2 0 0 1 19.07 9.45L15.54 12.99',
      role: GlyphRole.line,
    ),
    GlyphPath(
      'M12.99 15.54L9.45 19.07A3.2 3.2 0 0 1 4.93 14.55L8.46 11.01',
      role: GlyphRole.line,
    ),
    GlyphPolyline([
      GlyphVertex(9.17, 14.83),
      GlyphVertex(14.83, 9.17),
    ], role: GlyphRole.line),
  ]);

  static const settings = Glyph([
    GlyphPolyline([
      GlyphVertex(9.87, 5.44, 0.6),
      GlyphVertex(10.09, 3, 0.9),
      GlyphVertex(13.91, 3, 0.9),
      GlyphVertex(14.13, 5.44, 0.6),
      GlyphVertex(16.62, 6.87, 0.6),
      GlyphVertex(18.84, 5.84, 0.9),
      GlyphVertex(20.75, 9.16, 0.9),
      GlyphVertex(18.75, 10.57, 0.6),
      GlyphVertex(18.75, 13.43, 0.6),
      GlyphVertex(20.75, 14.84, 0.9),
      GlyphVertex(18.84, 18.16, 0.9),
      GlyphVertex(16.62, 17.13, 0.6),
      GlyphVertex(14.13, 18.56, 0.6),
      GlyphVertex(13.91, 21, 0.9),
      GlyphVertex(10.09, 21, 0.9),
      GlyphVertex(9.87, 18.56, 0.6),
      GlyphVertex(7.38, 17.13, 0.6),
      GlyphVertex(5.16, 18.16, 0.9),
      GlyphVertex(3.25, 14.84, 0.9),
      GlyphVertex(5.25, 13.43, 0.6),
      GlyphVertex(5.25, 10.57, 0.6),
      GlyphVertex(3.25, 9.16, 0.9),
      GlyphVertex(5.16, 5.84, 0.9),
      GlyphVertex(7.38, 6.87, 0.6),
    ], closed: true),
    GlyphCircle(12, 12, 3, role: GlyphRole.detail),
  ]);

  static const lockOpen = Glyph([
    GlyphBox(5, 10.5, 19, 20.8, 2.5),
    GlyphPath('M8.5 10.5V7A3.5 3.5 0 0 1 15.5 7', role: GlyphRole.line),
    GlyphPolyline([
      GlyphVertex(12, 14.4),
      GlyphVertex(12, 17),
    ], role: GlyphRole.detail),
  ]);

  static const key = Glyph([
    GlyphCircle(9.27, 7.99, 5),
    GlyphCircle(9.27, 7.99, 1.4, role: GlyphRole.detail, solid: true),
    GlyphPolyline([
      GlyphVertex(12.8, 11.53),
      GlyphVertex(19.73, 18.46, 0.8),
      GlyphVertex(17.19, 21.01),
    ], role: GlyphRole.line),
    GlyphPolyline([
      GlyphVertex(17.19, 15.91),
      GlyphVertex(15.07, 18.04),
    ], role: GlyphRole.line),
  ]);

  static const account = Glyph([
    GlyphCircle(12, 12, 8.8),
    GlyphCircle(12, 9.4, 2.8, role: GlyphRole.detail),
    GlyphArc(
      12,
      22.6,
      7,
      math.pi * -0.8087,
      math.pi * 0.6173,
      role: GlyphRole.detail,
    ),
  ]);

  static const status = Glyph([
    GlyphBox(3, 4.2, 21, 19.8, 4.5),
    GlyphPolyline([
      GlyphVertex(6.4, 12.3),
      GlyphVertex(8.8, 12.3, 0.5),
      GlyphVertex(10.4, 8.2, 0.5),
      GlyphVertex(13.4, 16.4, 0.5),
      GlyphVertex(15, 12.3, 0.5),
      GlyphVertex(17.6, 12.3),
    ], role: GlyphRole.detail),
  ]);

  static const verified = Glyph([
    GlyphPolyline([
      GlyphVertex(12, 2.9, 1.5),
      GlyphVertex(19.6, 5.5, 2),
      GlyphVertex(19.6, 12.5, 5),
      GlyphVertex(12, 21.1, 2.5),
      GlyphVertex(4.4, 12.5, 5),
      GlyphVertex(4.4, 5.5, 2),
    ], closed: true),
    GlyphPolyline([
      GlyphVertex(8.7, 11.8),
      GlyphVertex(11, 14.1),
      GlyphVertex(15.3, 9.6),
    ], role: GlyphRole.detail),
  ]);

  static const shuffle = Glyph([
    GlyphPolyline([
      GlyphVertex(3, 7),
      GlyphVertex(7, 7, 2),
      GlyphVertex(15, 17, 2),
      GlyphVertex(20.5, 17),
    ], role: GlyphRole.line),
    GlyphPath('M3 17H5Q7 17 8.25 15.44L8.69 14.88', role: GlyphRole.line),
    GlyphPath('M13.31 9.12L13.75 8.56Q15 7 17 7H20.5', role: GlyphRole.line),
    GlyphPolyline([
      GlyphVertex(17.5, 4),
      GlyphVertex(20.5, 7, 0.4),
      GlyphVertex(17.5, 10),
    ], role: GlyphRole.line),
    GlyphPolyline([
      GlyphVertex(17.5, 14),
      GlyphVertex(20.5, 17, 0.4),
      GlyphVertex(17.5, 20),
    ], role: GlyphRole.line),
  ]);

  static const devices = Glyph([
    GlyphPolyline([
      GlyphVertex(11.4, 14.5),
      GlyphVertex(4, 14.5, 2),
      GlyphVertex(4, 4, 2),
      GlyphVertex(18.8, 4, 2),
      GlyphVertex(18.8, 6.4),
    ], role: GlyphRole.line),
    GlyphPolyline([
      GlyphVertex(2.9, 18.2),
      GlyphVertex(11.4, 18.2),
    ], role: GlyphRole.line),
    GlyphBox(15, 10, 20.8, 20.5, 2),
  ]);

  static const wifi = Glyph([
    GlyphPath('M3.32 9.56 A13.5 13.5 0 0 1 20.68 9.56', role: GlyphRole.line),
    GlyphPath('M6.54 13.39 A8.5 8.5 0 0 1 17.46 13.39', role: GlyphRole.line),
    GlyphCircle(12, 18.6, 1.7, role: GlyphRole.line, solid: true),
  ]);
}
