import 'dart:math' as math;
import 'dart:ui' show clampDouble, lerpDouble;

import 'package:material_ui/material_ui.dart';

import 'model.dart';
import 'motion.dart';

const blue = Color(0xff378bff),
    green = Color(0xff61db9e),
    muted = Color(0xffacb3c0),
    panel = Color(0xff232529),
    line = Color(0xff393c42);
const gap = SizedBox(width: 12, height: 12);

Text label(
  String value, {
  Key? key,
  double size = 13,
  Color? color,
  FontWeight? weight,
  bool tabular = false,
}) => Text(
  value,
  key: key,
  maxLines: 1,
  overflow: TextOverflow.ellipsis,
  style: TextStyle(
    fontSize: size,
    color: color,
    fontWeight: weight,
    fontFeatures: tabular ? const [FontFeature.tabularFigures()] : null,
  ),
);

Widget box(
  Widget child, {
  double radius = 26,
  Color color = panel,
  EdgeInsets padding = const EdgeInsets.all(18),
  VoidCallback? tap,
  bool elastic = false,
  double elasticGrowth = 6.0,
  bool hoverLift = false,
  BorderSide? border,
}) => HoverSurface(
  color: color,
  radius: radius,
  padding: padding,
  onTap: tap,
  elastic: elastic,
  elasticGrowth: elasticGrowth,
  hoverLift: hoverLift,
  border: border,
  child: child,
);

// ---------------------------------------------------------------------------
// FlClash-style Upload/Download Chart: Gaussian blur + Fritsch-Carlson
// monotone cubic spline + smooth sample transition (0% CPU at rest)
// ---------------------------------------------------------------------------

class Chart extends StatelessWidget {
  final Meter meter;
  final bool upload;
  const Chart(this.meter, {required this.upload, super.key});

  @override
  Widget build(BuildContext context) {
    final color = upload ? const Color(0xff8fa8ff) : const Color(0xff43c6dc);
    final parts = rate(meter.history.last).split(' ');
    return box(
      Stack(
        fit: StackFit.expand,
        children: [
          Positioned.fill(
            top: 86,
            left: -2,
            right: -2,
            bottom: -2,
            child: _AnimatedSpeedLine(
              values: meter.history,
              revision: meter.revision,
              color: color,
            ),
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 15, 14, 0),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Icon(
                      upload
                          ? Icons.arrow_upward_rounded
                          : Icons.arrow_downward_rounded,
                      color: color,
                      size: 18,
                    ),
                    const SizedBox(width: 5),
                    label(upload ? '上传' : '下载', weight: FontWeight.w600),
                    const Spacer(),
                    Flexible(
                      child: FittedBox(
                        child: label(
                          '峰值 ${rate(meter.history.reduce(math.max))}',
                          size: 11,
                          color: muted,
                          tabular: true,
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 7),
                FittedBox(
                  child: Text.rich(
                    TextSpan(
                      children: [
                        TextSpan(
                          text: parts.first,
                          style: const TextStyle(
                            fontSize: 29,
                            fontWeight: FontWeight.w600,
                            height: 1.15,
                            fontFeatures: [FontFeature.tabularFigures()],
                          ),
                        ),
                        TextSpan(
                          text: '  ${parts.last}',
                          style: TextStyle(fontSize: 13, color: color),
                        ),
                      ],
                    ),
                  ),
                ),
                label(
                  '累计 ${rate(meter.bytes, speed: false)}',
                  size: 12,
                  color: muted,
                  tabular: true,
                ),
              ],
            ),
          ),
        ],
      ),
      padding: EdgeInsets.zero,
    );
  }
}

class _AnimatedSpeedLine extends StatefulWidget {
  const _AnimatedSpeedLine({
    required this.values,
    required this.revision,
    required this.color,
  });

  final List<double> values;
  final int revision;
  final Color color;

  @override
  State<_AnimatedSpeedLine> createState() => _AnimatedSpeedLineState();
}

class _AnimatedSpeedLineState extends State<_AnimatedSpeedLine>
    with SingleTickerProviderStateMixin {
  static const _sampleDuration = Duration(milliseconds: 280);
  static const _minScale = 4 * 1024.0;
  static const _sigma = 1.5;
  static final int _radius = (_sigma * 2.5).ceil();
  static final List<double> _kernel = [
    for (var d = 0; d <= _radius; d++)
      math.exp(-d * d / (2 * _sigma * _sigma)),
  ];

  late final AnimationController _controller = AnimationController(
    vsync: this,
    duration: _sampleDuration,
    value: 1,
  );
  late final CurvedAnimation _curve = CurvedAnimation(
    parent: _controller,
    curve: Curves.easeOutCubic,
  );

  late List<double> _from;
  late List<double> _to;
  late double _fromScale;
  late double _toScale;

  @override
  void initState() {
    super.initState();
    _to = _blur(widget.values);
    _from = _to;
    _toScale = _scaleOf(_to);
    _fromScale = _toScale;
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _controller.duration = motionDuration(context, _sampleDuration);
  }

  @override
  void didUpdateWidget(_AnimatedSpeedLine oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (identical(widget.values, oldWidget.values) &&
        widget.revision == oldWidget.revision) {
      return;
    }
    final next = _blur(widget.values);
    final nextScale = _scaleOf(next);
    final t = _curve.value;
    final current = _lerpList(_from, _to, t);
    final currentScale = lerpDouble(_fromScale, _toScale, t) ?? _toScale;

    if (widget.revision == 0 ||
        current.length != next.length ||
        _controller.duration == Duration.zero) {
      _from = next;
      _to = next;
      _fromScale = nextScale;
      _toScale = nextScale;
      _controller.value = 1;
      return;
    }

    // Check if the series actually changed visually; skip ticking if flat zero
    var changed = (nextScale - currentScale).abs() > 1e-3;
    if (!changed) {
      for (var i = 0; i < next.length; i++) {
        if ((next[i] - current[i]).abs() > 1e-3) {
          changed = true;
          break;
        }
      }
    }
    if (!changed) return;

    _from = current;
    _to = next;
    _fromScale = currentScale;
    _toScale = nextScale;
    _controller.forward(from: 0);
  }

  @override
  void dispose() {
    _curve.dispose();
    _controller.dispose();
    super.dispose();
  }

  static List<double> _blur(List<double> values) {
    final len = values.length;
    return [
      for (var i = 0; i < len; i++)
        () {
          var sum = 0.0;
          var weight = 0.0;
          final from = math.max(i - _radius, 0);
          final to = math.min(i + _radius, len - 1);
          for (var j = from; j <= to; j++) {
            final w = _kernel[(j - i).abs()];
            sum += w * values[j];
            weight += w;
          }
          return weight > 0 ? sum / weight : 0.0;
        }(),
    ];
  }

  static double _scaleOf(List<double> heights) =>
      heights.fold(_minScale, math.max) * 1.1;

  static List<double> _lerpList(List<double> a, List<double> b, double t) {
    if (t >= 1 || a.length != b.length) return b;
    if (t <= 0) return a;
    return [for (var i = 0; i < a.length; i++) a[i] + (b[i] - a[i]) * t];
  }

  @override
  Widget build(BuildContext context) {
    return RepaintBoundary(
      child: AnimatedBuilder(
        animation: _curve,
        builder: (_, _) {
          final t = _curve.value;
          return CustomPaint(
            painter: _MonotoneGraphPainter(
              data: _lerpList(_from, _to, t),
              scale: lerpDouble(_fromScale, _toScale, t) ?? _toScale,
              color: widget.color,
            ),
          );
        },
      ),
    );
  }
}

class _MonotoneGraphPainter extends CustomPainter {
  const _MonotoneGraphPainter({
    required this.data,
    required this.scale,
    required this.color,
  });

  final List<double> data;
  final double scale;
  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    if (size.width <= 0 || size.height <= 4 || data.length < 2) return;
    final step = size.width / (data.length - 1);
    final usable = size.height - 10;
    final points = [
      for (var i = 0; i < data.length; i++)
        Offset(
          i * step,
          size.height - 6 - (data[i] / scale).clamp(0.0, 1.0) * usable,
        ),
    ];

    final linePath = _monotonePath(points);
    final areaPath = Path.from(linePath)
      ..lineTo(size.width, size.height)
      ..lineTo(0, size.height)
      ..close();

    canvas.drawPath(
      areaPath,
      Paint()
        ..shader = LinearGradient(
          begin: Alignment.topCenter,
          end: Alignment.bottomCenter,
          colors: [
            color.withValues(alpha: 0.28),
            color.withValues(alpha: 0.025),
          ],
        ).createShader(Offset.zero & size),
    );
    canvas.drawPath(
      linePath,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2.0
        ..strokeCap = StrokeCap.round
        ..strokeJoin = StrokeJoin.round
        ..color = color,
    );
  }

  /// Fritsch-Carlson monotone cubic Hermite spline (from prism_ui/line_chart_motion.dart)
  static Path _monotonePath(List<Offset> points) {
    final path = Path();
    final m = points.length;
    if (m == 0) return path;
    path.moveTo(points.first.dx, points.first.dy);
    if (m == 1) return path;
    if (m == 2) {
      path.lineTo(points[1].dx, points[1].dy);
      return path;
    }

    final h = List<double>.filled(m - 1, 0);
    final d = List<double>.filled(m - 1, 0);
    for (var i = 0; i < m - 1; i++) {
      final dx = points[i + 1].dx - points[i].dx;
      h[i] = dx;
      d[i] = dx.abs() < 1e-6 ? 0 : (points[i + 1].dy - points[i].dy) / dx;
    }

    final t = List<double>.filled(m, 0);
    for (var i = 1; i < m - 1; i++) {
      if (d[i - 1] * d[i] <= 0) {
        t[i] = 0;
      } else {
        final w1 = 2 * h[i] + h[i - 1];
        final w2 = h[i] + 2 * h[i - 1];
        final weight = 2 * math.min(h[i - 1], h[i]) / (h[i - 1] + h[i]);
        t[i] = weight * (w1 + w2) / (w1 / d[i - 1] + w2 / d[i]);
      }
    }

    for (var i = 0; i < m - 1; i++) {
      if (d[i].abs() < 1e-9 || h[i] <= 1e-6) {
        t[i] = 0;
        t[i + 1] = 0;
      } else {
        final alpha = t[i] / d[i];
        final beta = t[i + 1] / d[i];
        final sumSq = alpha * alpha + beta * beta;
        if (sumSq > 9) {
          final tau = 3 / math.sqrt(sumSq);
          t[i] = tau * alpha * d[i];
          t[i + 1] = tau * beta * d[i];
        }
      }
    }

    for (var i = 0; i < m - 1; i++) {
      final dx = h[i];
      if (dx <= 1e-6) {
        path.lineTo(points[i + 1].dx, points[i + 1].dy);
        continue;
      }
      final minY = math.min(points[i].dy, points[i + 1].dy);
      final maxY = math.max(points[i].dy, points[i + 1].dy);
      final c1y = (points[i].dy + t[i] * dx / 3).clamp(minY, maxY);
      final c2y = (points[i + 1].dy - t[i + 1] * dx / 3).clamp(minY, maxY);
      path.cubicTo(
        points[i].dx + dx / 3,
        c1y,
        points[i + 1].dx - dx / 3,
        c2y,
        points[i + 1].dx,
        points[i + 1].dy,
      );
    }
    return path;
  }

  @override
  bool shouldRepaint(_MonotoneGraphPainter old) =>
      old.scale != scale || old.color != color || old.data != data;
}

// ---------------------------------------------------------------------------
// GlowBackdrop — FlClash status_backdrop.dart 6-lobed radial cookie bloom
// ---------------------------------------------------------------------------

const _kGlowSpan = Duration(milliseconds: 700);
const _kGlowTint = Duration(milliseconds: 450);
const _kGlowClose = Duration(milliseconds: 420);
const _kGlowCurve = Cubic(0.2, 0.9, 0.3, 1);

class GlowBackdrop extends StatefulWidget {
  const GlowBackdrop({
    super.key,
    required this.running,
    this.centerFromEnd = 74,
    this.buttonSize = 100,
    this.color = blue,
  });

  final bool running;
  final double centerFromEnd;
  final double buttonSize;
  final Color color;

  @override
  State<GlowBackdrop> createState() => _GlowBackdropState();
}

class _GlowBackdropState extends State<GlowBackdrop>
    with SingleTickerProviderStateMixin {
  late final AnimationController _controller = AnimationController(
    vsync: this,
    value: widget.running ? 1 : 0,
  );

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _controller
      ..duration = motionDuration(context, _kGlowSpan)
      ..reverseDuration = motionDuration(context, _kGlowClose);
  }

  @override
  void didUpdateWidget(GlowBackdrop oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.running != widget.running) {
      widget.running ? _controller.forward() : _controller.reverse();
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return RepaintBoundary(
      child: CustomPaint(
        painter: _GlowPainter(
          time: _controller,
          color: widget.color,
          centerFromEnd: widget.centerFromEnd,
          rest: widget.buttonSize * Power.closedShare + 16,
        ),
      ),
    );
  }
}

class _GlowPainter extends CustomPainter {
  _GlowPainter({
    required this.time,
    required this.color,
    required this.centerFromEnd,
    required this.rest,
  }) : super(repaint: time);

  static const _degree = math.pi / 180;
  static const _openExtent = 1.48;
  static const _openShift = -0.07;
  static const _restTurn = -88 * _degree;
  static const _openTurn = -28 * _degree;
  static const _restCenter = 0.24;
  static const _restEdge = 0.08;
  static const _openCenter = 0.22;
  static const _openEdge = 0.035;
  static const _darkStrength = 1.35;

  final Animation<double> time;
  final Color color;
  final double centerFromEnd;
  final double rest;

  @override
  void paint(Canvas canvas, Size size) {
    final tint = clampDouble(
      time.value * _kGlowSpan.inMicroseconds / _kGlowTint.inMicroseconds,
      0,
      1,
    );
    final open = _kGlowCurve.transform(time.value);
    final paint = Paint()
      ..shader = RadialGradient(
        radius: 0.5,
        colors: [
          color.withValues(
            alpha: (_darkStrength * lerpDouble(_restCenter, _openCenter, tint)!)
                .clamp(0.0, 1.0),
          ),
          color.withValues(
            alpha: (_darkStrength * lerpDouble(_restEdge, _openEdge, tint)!)
                .clamp(0.0, 1.0),
          ),
        ],
      ).createShader(const Rect.fromLTWH(0, 0, 1, 1));

    final extent = lerpDouble(rest, _openExtent * size.height, open)!;
    final path = cookieMorphPath(
      lobes: 6,
      progress: open,
      depth: 0.068,
      lobeFullness: -0.14,
      steps: 144,
    );

    canvas
      ..save()
      ..translate(size.width - centerFromEnd, size.height / 2)
      ..translate(_openShift * size.height * open, 0)
      ..rotate(lerpDouble(_restTurn, _openTurn, open)!)
      ..scale(extent)
      ..translate(-0.5, -0.5)
      ..drawPath(path, paint)
      ..restore();
  }

  @override
  bool shouldRepaint(_GlowPainter old) =>
      old.color != color ||
      old.centerFromEnd != centerFromEnd ||
      old.rest != rest;
}

// ---------------------------------------------------------------------------
// Power — FlClash BloomStartToggle (current_outbound_toggle.dart)
//
// Disconnected: solid primary circle with white power/import icon + label
// Connected: 500ms spring-overshoot morph into 9-lobed cookie (0.92 -> 1.10,
//   rotating 40 deg) + 40ms staggered dark inner disc bloom + color lerp.
// Interactive: ElasticPress swell & rubber-band drag + 150ms hover state layer.
// Idle CPU: 0% (no continuous spin).
// ---------------------------------------------------------------------------

const _kBloomSpan = Duration(milliseconds: 500);
const _kDiscDelay = Duration(milliseconds: 40);
const _kBloomDuration = Duration(milliseconds: 540);
const _kCloseDuration = Duration(milliseconds: 420);
const _kStateLayerDuration = Duration(milliseconds: 150);
const _kLabelFadeDuration = Duration(milliseconds: 160);
const _kBloomCurve = Cubic(0.3, 1.25, 0.5, 1);

double _bloomLayerAt(double time, [Duration delay = Duration.zero]) {
  final elapsed = time * _kBloomDuration.inMicroseconds - delay.inMicroseconds;
  return _kBloomCurve.transform(
    clampDouble(elapsed / _kBloomSpan.inMicroseconds, 0, 1),
  );
}

class Power extends StatefulWidget {
  final String text;
  final bool active;
  final VoidCallback? tap;
  const Power(this.text, this.active, this.tap, {super.key});

  static const double closedShare = 0.92;
  static const double baseSize = 102.0;

  @override
  State<Power> createState() => _PowerState();
}

class _PowerState extends State<Power> with SingleTickerProviderStateMixin {
  static const _glyphOnDisc = 0.6;

  late final AnimationController _controller = AnimationController(
    vsync: this,
    value: widget.active ? 1 : 0,
  );
  bool _hovered = false;
  bool _focused = false;

  double get _overlay => _focused
      ? 0.14
      : _hovered
      ? 0.09
      : 0.0;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _controller
      ..duration = motionDuration(context, _kBloomDuration)
      ..reverseDuration = motionDuration(context, _kCloseDuration);
  }

  @override
  void didUpdateWidget(Power oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.active != oldWidget.active) {
      widget.active ? _controller.forward() : _controller.reverse();
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final enabled = widget.tap != null;
    const primary = blue;
    const onPrimary = Colors.white;
    const activeIconColor = Color(0xff84bcff);
    const discColor = Color(0xff1f2533);

    return SizedBox.square(
      dimension: 114,
      child: Center(
        child: FocusableActionDetector(
          enabled: enabled,
          mouseCursor: enabled
              ? SystemMouseCursors.click
              : SystemMouseCursors.basic,
          onShowHoverHighlight: (v) {
            if (_hovered != v) setState(() => _hovered = v);
          },
          onFocusChange: (v) {
            if (_focused != v) setState(() => _focused = v);
          },
          child: GestureDetector(
            behavior: HitTestBehavior.opaque,
            onTap: widget.tap,
            child: ElasticPress(
              enabled: enabled,
              hoverLift: true,
              maxGrowth: 10,
              child: TweenAnimationBuilder<double>(
                tween: Tween(end: enabled ? _overlay : 0),
                duration: motionDuration(context, _kStateLayerDuration),
                builder: (_, overlay, _) => AnimatedBuilder(
                  animation: _controller,
                  builder: (_, _) {
                    final time = _controller.value;
                    final cookie = _bloomLayerAt(time);
                    final disc = _bloomLayerAt(time, _kDiscDelay);
                    final colorT = clampDouble(disc / _glyphOnDisc, 0, 1);
                    final iconColor = Color.lerp(
                      onPrimary,
                      activeIconColor,
                      colorT,
                    )!;
                    final fillColor = Color.alphaBlend(
                      onPrimary.withValues(alpha: overlay),
                      enabled ? primary : primary.withValues(alpha: 0.55),
                    );
                    return RepaintBoundary(
                      child: CustomPaint(
                        painter: _BloomPainter(
                          cookie: cookie,
                          disc: disc,
                          color: fillColor,
                          discColor: discColor,
                          focused: _focused,
                        ),
                        child: SizedBox.square(
                          dimension: Power.baseSize,
                          child: Center(
                            child: Column(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                Icon(
                                  widget.text == '导入'
                                      ? Icons.add_rounded
                                      : Icons.power_settings_new_rounded,
                                  color: iconColor,
                                  size: 25,
                                ),
                                const SizedBox(height: 1),
                                AnimatedSwitcher(
                                  duration: motionDuration(
                                    context,
                                    _kLabelFadeDuration,
                                  ),
                                  child: Text(
                                    widget.text,
                                    key: ValueKey(widget.text),
                                    maxLines: 1,
                                    style: TextStyle(
                                      fontSize: 12.5,
                                      fontWeight: FontWeight.w600,
                                      color: Color.lerp(
                                        onPrimary,
                                        const Color(0xffe9f1ff),
                                        colorT,
                                      ),
                                    ),
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ),
                      ),
                    );
                  },
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _BloomPainter extends CustomPainter {
  const _BloomPainter({
    required this.cookie,
    required this.disc,
    required this.color,
    required this.discColor,
    required this.focused,
  });

  static const _cookieSize = 1.1;
  static const _discSize = 0.68;
  static const _discShadow = Color(0x3a000000);
  static const _discShadowOffset = Offset(0, 2);
  static const _discShadowSigma = 3.2;

  final double cookie;
  final double disc;
  final Color color;
  final Color discColor;
  final bool focused;

  @override
  void paint(Canvas canvas, Size size) {
    final center = size.center(Offset.zero);
    final path = cookieMorphPath(
      lobes: 9,
      progress: cookie,
      depth: 0.056,
      lobeFullness: -0.16,
      steps: 180,
    );
    final extent =
        size.width * lerpDouble(Power.closedShare, _cookieSize, cookie)!;
    final turn = cookie * 2 * math.pi / 9;

    // Soft primary glow shadow beneath the button
    canvas
      ..save()
      ..translate(center.dx, center.dy + 4)
      ..rotate(turn)
      ..scale(extent)
      ..translate(-0.5, -0.5)
      ..drawPath(
        path,
        Paint()
          ..color = color.withValues(alpha: 0.26)
          ..maskFilter = MaskFilter.blur(BlurStyle.normal, 7 / extent),
      )
      ..restore();

    canvas
      ..save()
      ..translate(center.dx, center.dy)
      ..rotate(turn)
      ..scale(extent)
      ..translate(-0.5, -0.5)
      ..drawPath(path, Paint()..color = color);
    if (focused) {
      canvas.drawPath(
        path,
        Paint()
          ..style = PaintingStyle.stroke
          ..strokeWidth = 2.2 / extent
          ..color = Colors.white.withValues(alpha: 0.72),
      );
    }
    canvas.restore();

    if (disc > 0.001) {
      final radius = (size.width * _discSize / 2 * disc).clamp(0.0, size.width);
      canvas
        ..drawCircle(
          center + _discShadowOffset * disc,
          radius,
          Paint()
            ..color = _discShadow
            ..maskFilter = const MaskFilter.blur(
              BlurStyle.normal,
              _discShadowSigma,
            ),
        )
        ..drawCircle(center, radius, Paint()..color = discColor);
    }
  }

  @override
  bool shouldRepaint(_BloomPainter old) =>
      old.cookie != cookie ||
      old.disc != disc ||
      old.color != color ||
      old.discColor != discColor ||
      old.focused != focused;
}
