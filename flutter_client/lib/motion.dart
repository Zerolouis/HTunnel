import 'dart:async';
import 'dart:math' as math;
import 'dart:ui' show clampDouble, lerpDouble;

import 'package:flutter/foundation.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter/physics.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/scheduler.dart';
import 'package:material_ui/material_ui.dart';

// ---------------------------------------------------------------------------
// FlClash / prism_ui Motion Primitives
// ---------------------------------------------------------------------------

const kTabFadeDuration = Duration(milliseconds: 240);
const kSurfaceMotionDuration = Duration(milliseconds: 200);
const kHoverFadeDuration = Duration(milliseconds: 65);
const kSidebarExpandDuration = Duration(milliseconds: 250);
const kIndicatorSlideDuration = Duration(milliseconds: 320);
const kNavVisibilityDuration = Duration(milliseconds: 300);
const kEntryDuration = Duration(milliseconds: 240);

Duration motionDuration(BuildContext context, Duration duration) =>
    MediaQuery.disableAnimationsOf(context) ? Duration.zero : duration;

/// Plays [spring] over the first [seconds] of an animation, easing out the
/// tiny residual so the curve lands cleanly at 1.0 (from prism_ui/motion.dart).
class SpringCurve extends Curve {
  SpringCurve(SpringDescription spring, {required this.seconds})
    : _simulation = SpringSimulation(spring, 0, 1, 0);

  final double seconds;
  final SpringSimulation _simulation;
  late final double _residual = 1 - _simulation.x(seconds);

  @override
  double transformInternal(double t) =>
      _simulation.x(t * seconds) + _residual * t;
}

/// Ticker-driven spring value that preserves continuous velocity when
/// retargeted mid-flight and stops its ticker completely once settled.
class SpringValue extends ChangeNotifier implements ValueListenable<double> {
  SpringValue(TickerProvider vsync, this._value, {this.rest = 1e-3}) {
    _ticker = vsync.createTicker(_tick);
  }

  final double rest;
  late final Ticker _ticker;
  double _value;
  double _target = 0;
  SpringSimulation? _simulation;
  double _now = 0;
  double _start = 0;

  @override
  double get value => _value;

  double get target => _simulation == null ? _value : _target;

  double get velocity => _simulation?.dx(_now - _start) ?? 0;

  bool get isAnimating => _ticker.isActive;

  void springTo(double target, SpringDescription spring) {
    if (_simulation == null && (_value - target).abs() <= rest) {
      if (_value != target) {
        _value = target;
        notifyListeners();
      }
      return;
    }
    _simulation = SpringSimulation(
      spring,
      _value,
      target,
      velocity,
      tolerance: Tolerance(
        distance: rest,
        velocity: rest * math.sqrt(spring.stiffness / spring.mass),
      ),
    );
    _target = target;
    if (_ticker.isActive) {
      _start = _now;
      return;
    }
    _now = _start = 0;
    _ticker.start();
  }

  void jumpTo(double value) {
    _simulation = null;
    _ticker.stop();
    if (_value == value) return;
    _value = value;
    notifyListeners();
  }

  void _tick(Duration elapsed) {
    _now = elapsed.inMicroseconds / Duration.microsecondsPerSecond;
    final simulation = _simulation!;
    final time = _now - _start;
    if (simulation.isDone(time)) {
      _value = _target;
      _simulation = null;
      _ticker.stop();
    } else {
      _value = simulation.x(time);
    }
    notifyListeners();
  }

  @override
  void dispose() {
    _ticker.dispose();
    super.dispose();
  }
}

// Spring presets matching FlClash / prism_ui
final _kTrackSpring = SpringDescription.withDurationAndBounce(
  duration: const Duration(milliseconds: 120),
);
final _kPressSpring = SpringDescription.withDampingRatio(
  mass: 1,
  stiffness: 311,
  ratio: 0.593,
);
final _kSettleSpring = SpringDescription.withDurationAndBounce(
  duration: const Duration(milliseconds: 420),
  bounce: 0.24,
);
final _kDockTravelSpring = SpringDescription.withDurationAndBounce(
  duration: const Duration(milliseconds: 380),
  bounce: 0.16,
);
final _kDockLiftSpring = SpringDescription.withDurationAndBounce(
  duration: const Duration(milliseconds: 240),
);
final _kDockJellySpring = SpringDescription.withDampingRatio(
  mass: 1,
  stiffness: 115,
  ratio: 0.44,
);
const _kBannerDropSpring = SpringDescription(
  mass: 1,
  stiffness: 256,
  damping: 27.2,
);

double _rubberBand(double overshoot, double limit) {
  if (limit <= 0) return 0;
  final pull = 1 - 1 / (overshoot.abs() * 0.55 / limit + 1);
  return limit * pull * overshoot.sign;
}

double _saturate(double value) => 1 - 2 / (math.exp(2 * value) + 1);

// ---------------------------------------------------------------------------
// ElasticPress — paint-only elastic swell & rubber-band drag pull
// ---------------------------------------------------------------------------

class ElasticPress extends StatefulWidget {
  const ElasticPress({
    super.key,
    this.enabled = true,
    this.hoverLift = false,
    this.maxGrowth = 10.0,
    this.maxPull,
    required this.child,
  });

  final bool enabled;
  final bool hoverLift;
  final double maxGrowth;
  final double? maxPull;
  final Widget child;

  static double growthOf(double side, {double maxGrowth = 10.0}) {
    if (side <= 0) return 0;
    return math.min(0.16, maxGrowth / side);
  }

  @override
  State<ElasticPress> createState() => _ElasticPressState();
}

class _ElasticPressState extends State<ElasticPress>
    with TickerProviderStateMixin {
  static const _liftSnap = 0.96;
  static const _hoverSwell = 0.28;
  static const _pullLimit = 0.12;
  static const _pullStretch = 0.38;

  late final SpringValue _lift = SpringValue(this, 0);
  late final SpringValue _hover = SpringValue(this, 0);
  late final SpringValue _pullX = SpringValue(this, 0);
  late final SpringValue _pullY = SpringValue(this, 0);
  late final Listenable _motion = Listenable.merge([
    _lift,
    _hover,
    _pullX,
    _pullY,
  ]);
  int? _pointer;
  Offset _origin = Offset.zero;
  bool _releasing = false;

  @override
  void initState() {
    super.initState();
    _lift.addListener(_settle);
  }

  @override
  void didUpdateWidget(ElasticPress oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!widget.enabled && oldWidget.enabled) {
      _pointer = null;
      _releasing = false;
      _lift.springTo(0, _kPressSpring);
      _hover.springTo(0, _kSettleSpring);
      _pullX.springTo(0, _kPressSpring);
      _pullY.springTo(0, _kPressSpring);
    }
  }

  @override
  void dispose() {
    _lift.dispose();
    _hover.dispose();
    _pullX.dispose();
    _pullY.dispose();
    super.dispose();
  }

  bool get _disabledAnimations => MediaQuery.disableAnimationsOf(context);

  void _handlePointerDown(PointerDownEvent event) {
    if (!widget.enabled ||
        _disabledAnimations ||
        _pointer != null ||
        event.buttons & kPrimaryButton == 0) {
      return;
    }
    _pointer = event.pointer;
    _origin = event.localPosition;
    _releasing = false;
    _lift.springTo(1, _kPressSpring);
  }

  void _handlePointerMove(PointerMoveEvent event) {
    if (!mounted || event.pointer != _pointer || _disabledAnimations) return;
    final box = context.findRenderObject() as RenderBox?;
    if (box == null || !box.hasSize) return;
    final limit = widget.maxPull ?? box.size.shortestSide * _pullLimit;
    final pull = event.localPosition - _origin;
    _pullX.springTo(_rubberBand(pull.dx, limit), _kTrackSpring);
    _pullY.springTo(_rubberBand(pull.dy, limit), _kTrackSpring);
  }

  void _handlePointerEnd(PointerEvent event) {
    if (!mounted || event.pointer != _pointer) return;
    _pointer = null;
    _pullX.springTo(0, _kPressSpring);
    _pullY.springTo(0, _kPressSpring);
    _releasing = true;
    _settle();
  }

  void _settle() {
    if (!_releasing || _lift.value < _liftSnap) return;
    _releasing = false;
    _lift.springTo(0, _kPressSpring);
  }

  void _handleHover(bool entered) {
    if (!mounted || !widget.hoverLift || _disabledAnimations) return;
    _hover.springTo(
      widget.enabled && entered ? _hoverSwell : 0,
      _kSettleSpring,
    );
  }

  @override
  Widget build(BuildContext context) {
    Widget body = Listener(
      behavior: HitTestBehavior.translucent,
      onPointerDown: _handlePointerDown,
      onPointerMove: _handlePointerMove,
      onPointerUp: _handlePointerEnd,
      onPointerCancel: _handlePointerEnd,
      child: widget.child,
    );
    if (widget.hoverLift) {
      body = MouseRegion(
        opaque: false,
        onEnter: (_) => _handleHover(true),
        onExit: (_) => _handleHover(false),
        child: body,
      );
    }
    return AnimatedBuilder(
      animation: _motion,
      builder: (_, child) => _PressTransform(
        lift: _lift.value + (1 - _lift.value) * _hover.value,
        pull: Offset(_pullX.value, _pullY.value),
        maxGrowth: widget.maxGrowth,
        pullStretch: _pullStretch,
        child: child,
      ),
      child: body,
    );
  }
}

class _PressTransform extends SingleChildRenderObjectWidget {
  const _PressTransform({
    required this.lift,
    required this.pull,
    required this.maxGrowth,
    required this.pullStretch,
    super.child,
  });

  final double lift;
  final Offset pull;
  final double maxGrowth;
  final double pullStretch;

  @override
  RenderObject createRenderObject(BuildContext context) =>
      _RenderPressTransform(lift, pull, maxGrowth, pullStretch);

  @override
  void updateRenderObject(
    BuildContext context,
    _RenderPressTransform renderObject,
  ) {
    renderObject
      ..lift = lift
      ..pull = pull
      ..maxGrowth = maxGrowth
      ..pullStretch = pullStretch;
  }
}

class _RenderPressTransform extends RenderProxyBox {
  _RenderPressTransform(
    this._lift,
    this._pull,
    this._maxGrowth,
    this._pullStretch,
  );

  double _lift;
  Offset _pull;
  double _maxGrowth;
  double _pullStretch;

  set lift(double v) {
    if (v == _lift) return;
    _lift = v;
    markNeedsPaint();
  }

  set pull(Offset v) {
    if (v == _pull) return;
    _pull = v;
    markNeedsPaint();
  }

  set maxGrowth(double v) {
    if (v == _maxGrowth) return;
    _maxGrowth = v;
    markNeedsPaint();
  }

  set pullStretch(double v) {
    if (v == _pullStretch) return;
    _pullStretch = v;
    markNeedsPaint();
  }

  Matrix4 get _transform {
    final bounds = Offset.zero & size;
    final swell =
        1 + _lift * ElasticPress.growthOf(bounds.longestSide, maxGrowth: _maxGrowth);
    final sx =
        size.width > 0 ? swell * (1 + _pull.dx.abs() / size.width * _pullStretch) : swell;
    final sy =
        size.height > 0 ? swell * (1 + _pull.dy.abs() / size.height * _pullStretch) : swell;
    final c = bounds.center;
    return Matrix4.diagonal3Values(sx, sy, 1)..setTranslationRaw(
      c.dx * (1 - sx) + _pull.dx,
      c.dy * (1 - sy) + _pull.dy,
      0,
    );
  }

  @override
  void paint(PaintingContext context, Offset offset) {
    if (child == null || size.isEmpty || (_lift == 0 && _pull == Offset.zero)) {
      layer = null;
      super.paint(context, offset);
      return;
    }
    layer = context.pushTransform(
      needsCompositing,
      offset,
      _transform,
      super.paint,
      oldLayer: layer is TransformLayer ? layer as TransformLayer? : null,
    );
  }
}

// ---------------------------------------------------------------------------
// HoverSurface — smooth color morph + crisp desktop hover tint
// ---------------------------------------------------------------------------

class HoverSurface extends StatefulWidget {
  const HoverSurface({
    super.key,
    required this.color,
    required this.radius,
    this.padding = const EdgeInsets.all(18),
    this.border,
    this.onTap,
    this.elastic = false,
    this.elasticGrowth = 6.0,
    this.hoverLift = false,
    this.hoverColor,
    required this.child,
  });

  final Color color;
  final double radius;
  final EdgeInsetsGeometry padding;
  final BorderSide? border;
  final VoidCallback? onTap;
  final bool elastic;
  final double elasticGrowth;
  final bool hoverLift;
  final Color? hoverColor;
  final Widget child;

  @override
  State<HoverSurface> createState() => _HoverSurfaceState();
}

class _HoverSurfaceState extends State<HoverSurface> {
  bool _hovered = false;

  @override
  Widget build(BuildContext context) {
    final interactive = widget.onTap != null;
    final hoverTint =
        widget.hoverColor ?? Colors.white.withValues(alpha: 0.045);
    final effectiveColor = interactive && _hovered
        ? Color.alphaBlend(hoverTint, widget.color)
        : widget.color;
    final borderRadius = BorderRadius.circular(widget.radius);

    Widget surface = AnimatedContainer(
      duration: motionDuration(
        context,
        _hovered ? kHoverFadeDuration : kSurfaceMotionDuration,
      ),
      curve: Curves.fastOutSlowIn,
      decoration: BoxDecoration(
        color: effectiveColor,
        borderRadius: borderRadius,
        border: widget.border != null
            ? Border.fromBorderSide(widget.border!)
            : null,
      ),
      clipBehavior: Clip.antiAlias,
      child: Material(
        type: MaterialType.transparency,
        child: interactive
            ? InkWell(
                borderRadius: borderRadius,
                hoverColor: Colors.transparent,
                splashColor: Colors.white.withValues(alpha: 0.07),
                highlightColor: Colors.white.withValues(alpha: 0.04),
                onHover: (v) {
                  if (_hovered != v) setState(() => _hovered = v);
                },
                onTap: widget.onTap,
                child: Padding(padding: widget.padding, child: widget.child),
              )
            : Padding(padding: widget.padding, child: widget.child),
      ),
    );

    if (interactive && widget.elastic) {
      surface = ElasticPress(
        hoverLift: widget.hoverLift,
        maxGrowth: widget.elasticGrowth,
        child: surface,
      );
    }
    return surface;
  }
}

// ---------------------------------------------------------------------------
// AnimatedNavVisibility — sidebar / bottom dock slide + size + fade
// ---------------------------------------------------------------------------

class AnimatedNavVisibility extends StatefulWidget {
  const AnimatedNavVisibility.sidebar({
    super.key,
    required this.visible,
    required this.child,
  }) : _axis = Axis.horizontal,
       _alignment = AlignmentDirectional.topStart,
       _hiddenOffset = const Offset(-1, 0);

  const AnimatedNavVisibility.bottomNavigation({
    super.key,
    required this.visible,
    required this.child,
  }) : _axis = Axis.vertical,
       _alignment = AlignmentDirectional.bottomStart,
       _hiddenOffset = const Offset(0, 1);

  final bool visible;
  final Axis _axis;
  final AlignmentGeometry _alignment;
  final Offset _hiddenOffset;
  final Widget child;

  @override
  State<AnimatedNavVisibility> createState() => _AnimatedNavVisibilityState();
}

class _AnimatedNavVisibilityState extends State<AnimatedNavVisibility>
    with SingleTickerProviderStateMixin {
  late final AnimationController _controller;
  late final CurvedAnimation _animation;
  late Widget _presentedChild;
  late bool _includeChild;

  @override
  void initState() {
    super.initState();
    _presentedChild = widget.child;
    _includeChild = widget.visible;
    _controller = AnimationController(
      value: widget.visible ? 1 : 0,
      duration: kNavVisibilityDuration,
      reverseDuration: kNavVisibilityDuration,
      vsync: this,
    )..addStatusListener(_handleStatus);
    _animation = CurvedAnimation(
      parent: _controller,
      curve: Curves.easeOutCubic,
      reverseCurve: const FlippedCurve(Curves.easeInCubic),
    );
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final d = motionDuration(context, kNavVisibilityDuration);
    _controller
      ..duration = d
      ..reverseDuration = d;
  }

  @override
  void didUpdateWidget(AnimatedNavVisibility oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.visible == oldWidget.visible) {
      if (widget.visible) _presentedChild = widget.child;
      return;
    }
    if (widget.visible) {
      _presentedChild = widget.child;
      _includeChild = true;
      _controller.forward();
      return;
    }
    if (_controller.isDismissed) {
      _includeChild = false;
      return;
    }
    _controller.reverse();
  }

  void _handleStatus(AnimationStatus status) {
    if (status == AnimationStatus.dismissed && !widget.visible && _includeChild) {
      setState(() => _includeChild = false);
    }
  }

  @override
  void dispose() {
    _controller.removeStatusListener(_handleStatus);
    _animation.dispose();
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final content = _includeChild
        ? AnimatedBuilder(
            animation: _animation,
            builder: (_, child) => ClipRect(
              clipBehavior: _controller.isCompleted ? Clip.none : Clip.hardEdge,
              child: Align(
                alignment: widget._alignment,
                widthFactor: widget._axis == Axis.horizontal
                    ? math.max(_animation.value, 0)
                    : null,
                heightFactor: widget._axis == Axis.vertical
                    ? math.max(_animation.value, 0)
                    : null,
                child: child,
              ),
            ),
            child: FadeTransition(
              opacity: _animation,
              child: SlideTransition(
                position: _animation.drive(
                  Tween(begin: widget._hiddenOffset, end: Offset.zero),
                ),
                child: _presentedChild,
              ),
            ),
          )
        : const SizedBox.shrink();
    return ExcludeSemantics(
      excluding: !widget.visible,
      child: ExcludeFocus(
        excluding: !widget.visible,
        child: IgnorePointer(ignoring: !widget.visible, child: content),
      ),
    );
  }
}

// ---------------------------------------------------------------------------
// StretchingSelectionIndicator — FlClash sidebar indicator pill
// ---------------------------------------------------------------------------

class StretchingSelectionIndicator extends StatefulWidget {
  const StretchingSelectionIndicator({
    super.key,
    required this.color,
    required this.index,
    required this.stride,
    this.start = 0,
    this.indicatorWidth = 3.5,
    this.indicatorHeight = 20.0,
    this.itemHeight = 48.0,
  });

  final Color color;
  final int index;
  final double stride;
  final double start;
  final double indicatorWidth;
  final double indicatorHeight;
  final double itemHeight;

  @override
  State<StretchingSelectionIndicator> createState() =>
      _StretchingSelectionIndicatorState();
}

class _StretchingSelectionIndicatorState
    extends State<StretchingSelectionIndicator>
    with SingleTickerProviderStateMixin {
  late final AnimationController _controller = AnimationController(
    vsync: this,
    duration: kIndicatorSlideDuration,
    value: 1,
  );
  late int _from = widget.index;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _controller.duration = motionDuration(context, kIndicatorSlideDuration);
  }

  @override
  void didUpdateWidget(StretchingSelectionIndicator oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.index != widget.index) {
      _from = oldWidget.index;
      _controller.forward(from: 0);
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  double _topOf(int index) =>
      index * widget.stride + (widget.itemHeight - widget.indicatorHeight) / 2;

  @override
  Widget build(BuildContext context) {
    return AnimatedBuilder(
      animation: _controller,
      builder: (_, child) {
        final t = _controller.value;
        final from = _topOf(_from);
        final to = _topOf(widget.index);
        final lead = Curves.easeOutCubic.transform(math.min(1.0, t / 0.6));
        final trail = Curves.easeInOutCubic.transform(
          math.max(0.0, (t - 0.35) / 0.65),
        );
        final (top, bottom) = to >= from
            ? (lerpDouble(from, to, trail)!, lerpDouble(from, to, lead)!)
            : (lerpDouble(from, to, lead)!, lerpDouble(from, to, trail)!);
        return PositionedDirectional(
          start: widget.start,
          top: top,
          width: widget.indicatorWidth,
          height: bottom - top + widget.indicatorHeight,
          child: child!,
        );
      },
      child: IgnorePointer(
        child: DecoratedBox(
          decoration: ShapeDecoration(
            color: widget.color,
            shape: const StadiumBorder(),
          ),
        ),
      ),
    );
  }
}

// ---------------------------------------------------------------------------
// FloatingPillDock — FlClash NavigationDock with spring sliding lens & jelly
// ---------------------------------------------------------------------------

class DockItem {
  const DockItem({required this.icon, required this.label});
  final IconData icon;
  final String label;
}

class FloatingPillDock extends StatefulWidget {
  const FloatingPillDock({
    super.key,
    required this.items,
    required this.selectedIndex,
    required this.onSelected,
    required this.surfaceColor,
    required this.lensColor,
    required this.activeColor,
    required this.inactiveColor,
    required this.borderColor,
  });

  final List<DockItem> items;
  final int selectedIndex;
  final ValueChanged<int> onSelected;
  final Color surfaceColor;
  final Color lensColor;
  final Color activeColor;
  final Color inactiveColor;
  final Color borderColor;

  @override
  State<FloatingPillDock> createState() => _FloatingPillDockState();
}

class _FloatingPillDockState extends State<FloatingPillDock>
    with TickerProviderStateMixin {
  static const _barPadding = 5.0;
  static const _jellySpeed = 3.2;
  static const _jellyStretch = 0.16;
  static const _jellyAspect = 1.25;

  late final SpringValue _lens = SpringValue(this, widget.selectedIndex.toDouble());
  late final SpringValue _lift = SpringValue(this, 0);
  late final SpringValue _jelly = SpringValue(this, 0, rest: 3e-3);
  late final Listenable _motion = Listenable.merge([_lens, _lift, _jelly]);

  bool _dragging = false;
  int? _dragTarget;

  @override
  void initState() {
    super.initState();
    _lens.addListener(_updateJelly);
  }

  @override
  void didUpdateWidget(FloatingPillDock oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.selectedIndex != widget.selectedIndex && !_dragging) {
      if (MediaQuery.disableAnimationsOf(context)) {
        _lens.jumpTo(widget.selectedIndex.toDouble());
      } else {
        _lens.springTo(widget.selectedIndex.toDouble(), _kDockTravelSpring);
      }
    }
  }

  void _updateJelly() {
    if (MediaQuery.disableAnimationsOf(context)) return;
    final v = _lens.velocity;
    final target = _saturate(v.abs() / _jellySpeed) * _jellyStretch;
    if ((target - _jelly.target).abs() > 0.01) {
      _jelly.springTo(target, _kDockJellySpring);
    }
  }

  @override
  void dispose() {
    _lens.dispose();
    _lift.dispose();
    _jelly.dispose();
    super.dispose();
  }

  int _indexForX(double dx, double innerWidth) {
    final count = widget.items.length;
    if (innerWidth <= 0 || count <= 1) return 0;
    final cell = innerWidth / count;
    return ((dx - _barPadding) / cell).floor().clamp(0, count - 1);
  }

  double _posForX(double dx, double innerWidth) {
    final count = widget.items.length;
    if (innerWidth <= 0 || count <= 1) return 0;
    final cell = innerWidth / count;
    final raw = (dx - _barPadding - cell / 2) / cell;
    if (raw < 0) return _rubberBand(raw, 0.28);
    if (raw > count - 1) return (count - 1) + _rubberBand(raw - (count - 1), 0.28);
    return raw;
  }

  @override
  Widget build(BuildContext context) {
    final count = widget.items.length;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 8, horizontal: 12),
      child: Center(
        heightFactor: 1,
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 390),
          child: ElasticPress(
            maxGrowth: 6,
            maxPull: 5,
            child: LayoutBuilder(
              builder: (context, constraints) {
                final totalWidth = constraints.maxWidth;
                final innerWidth = math.max(0.0, totalWidth - _barPadding * 2);
                final cellWidth = count > 0 ? innerWidth / count : 0.0;
                return GestureDetector(
                  behavior: HitTestBehavior.opaque,
                  onHorizontalDragStart: (d) {
                    _dragging = true;
                    _lift.springTo(1, _kDockLiftSpring);
                    final pos = _posForX(d.localPosition.dx, innerWidth);
                    _lens.springTo(pos, _kTrackSpring);
                    _dragTarget = _indexForX(d.localPosition.dx, innerWidth);
                  },
                  onHorizontalDragUpdate: (d) {
                    final pos = _posForX(d.localPosition.dx, innerWidth);
                    _lens.springTo(pos, _kTrackSpring);
                    _dragTarget = _indexForX(d.localPosition.dx, innerWidth);
                  },
                  onHorizontalDragEnd: (_) {
                    final target = _dragTarget ?? widget.selectedIndex;
                    _dragging = false;
                    _dragTarget = null;
                    _lift.springTo(0, _kDockLiftSpring);
                    _jelly.springTo(0, _kDockJellySpring);
                    _lens.springTo(target.toDouble(), _kDockTravelSpring);
                    if (target != widget.selectedIndex) {
                      widget.onSelected(target);
                    }
                  },
                  onHorizontalDragCancel: () {
                    _dragging = false;
                    _dragTarget = null;
                    _lift.springTo(0, _kDockLiftSpring);
                    _jelly.springTo(0, _kDockJellySpring);
                    _lens.springTo(
                      widget.selectedIndex.toDouble(),
                      _kDockTravelSpring,
                    );
                  },
                  child: DecoratedBox(
                    decoration: BoxDecoration(
                      color: widget.surfaceColor,
                      borderRadius: BorderRadius.circular(36),
                      border: Border.all(color: widget.borderColor),
                      boxShadow: [
                        BoxShadow(
                          color: Colors.black.withValues(alpha: 0.36),
                          blurRadius: 18,
                          offset: const Offset(0, 6),
                        ),
                      ],
                    ),
                    child: Padding(
                      padding: const EdgeInsets.all(_barPadding),
                      child: SizedBox(
                        height: 52,
                        child: Stack(
                          clipBehavior: Clip.none,
                          children: [
                            AnimatedBuilder(
                              animation: _motion,
                              builder: (_, _) {
                                final pos = _lens.value;
                                final lift = _lift.value;
                                final stretch = _jelly.value;
                                final w =
                                    (cellWidth + lift * 6) * (1 + stretch);
                                final h =
                                    (52.0 + lift * 4) *
                                    (1 - stretch * _jellyAspect).clamp(0.76, 1.0);
                                final centerX = (pos + 0.5) * cellWidth;
                                return Positioned(
                                  left: centerX - w / 2,
                                  top: (52.0 - h) / 2,
                                  width: math.max(0, w),
                                  height: math.max(0, h),
                                  child: IgnorePointer(
                                    child: DecoratedBox(
                                      decoration: ShapeDecoration(
                                        color: Color.lerp(
                                          widget.lensColor,
                                          Colors.white.withValues(alpha: 0.16),
                                          lift * 0.25,
                                        ),
                                        shape: const StadiumBorder(),
                                      ),
                                    ),
                                  ),
                                );
                              },
                            ),
                            Row(
                              children: [
                                for (int i = 0; i < count; i++)
                                  Expanded(
                                    child: Material(
                                      type: MaterialType.transparency,
                                      child: InkWell(
                                        borderRadius: BorderRadius.circular(28),
                                        splashColor: Colors.white.withValues(
                                          alpha: 0.07,
                                        ),
                                        highlightColor: Colors.transparent,
                                        onTap: () => widget.onSelected(i),
                                        child: AnimatedBuilder(
                                          animation: _lens,
                                          builder: (_, _) {
                                            final proximity = (1 -
                                                    (_lens.value - i).abs())
                                                .clamp(0.0, 1.0);
                                            final color = Color.lerp(
                                              widget.inactiveColor,
                                              widget.activeColor,
                                              proximity,
                                            )!;
                                            return Column(
                                              mainAxisAlignment:
                                                  MainAxisAlignment.center,
                                              children: [
                                                Transform.scale(
                                                  scale: 1 + proximity * 0.06,
                                                  child: Icon(
                                                    widget.items[i].icon,
                                                    size: 21,
                                                    color: color,
                                                  ),
                                                ),
                                                const SizedBox(height: 3),
                                                Text(
                                                  widget.items[i].label,
                                                  maxLines: 1,
                                                  overflow:
                                                      TextOverflow.ellipsis,
                                                  style: TextStyle(
                                                    fontSize: 11,
                                                    color: color,
                                                    fontWeight: proximity > 0.5
                                                        ? FontWeight.w600
                                                        : FontWeight.w400,
                                                  ),
                                                ),
                                              ],
                                            );
                                          },
                                        ),
                                      ),
                                    ),
                                  ),
                              ],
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
    );
  }
}

// ---------------------------------------------------------------------------
// FadeThroughSwitcher — FlClash prism_ui/fade_through.dart top-aligned page swap
// ---------------------------------------------------------------------------

class _SwitcherEntry {
  _SwitcherEntry({
    required this.primary,
    required this.secondary,
    required this.transition,
    required this.child,
  });

  final AnimationController primary;
  final AnimationController secondary;
  Widget transition;
  Widget child;

  void dispose() {
    primary.dispose();
    secondary.dispose();
  }
}

class FadeThroughSwitcher extends StatefulWidget {
  const FadeThroughSwitcher({
    super.key,
    this.duration = kTabFadeDuration,
    required this.child,
  });

  final Duration duration;
  final Widget child;

  @override
  State<FadeThroughSwitcher> createState() => _FadeThroughSwitcherState();
}

class _FadeThroughSwitcherState extends State<FadeThroughSwitcher>
    with TickerProviderStateMixin {
  static final _inCurve = CurveTween(curve: const Cubic(0.0, 0.0, 0.2, 1.0));
  static final _outCurve = CurveTween(curve: const Cubic(0.4, 0.0, 1.0, 1.0));

  static final _scaleIn = TweenSequence<double>([
    TweenSequenceItem(tween: ConstantTween(0.965), weight: 5 / 20),
    TweenSequenceItem(
      tween: Tween(begin: 0.965, end: 1.0).chain(_inCurve),
      weight: 15 / 20,
    ),
  ]);
  static final _fadeIn = TweenSequence<double>([
    TweenSequenceItem(tween: ConstantTween(0.0), weight: 5 / 20),
    TweenSequenceItem(
      tween: Tween(begin: 0.0, end: 1.0).chain(_inCurve),
      weight: 15 / 20,
    ),
  ]);
  static final _fadeOut = TweenSequence<double>([
    TweenSequenceItem(
      tween: Tween(begin: 1.0, end: 0.0).chain(_outCurve),
      weight: 5 / 20,
    ),
    TweenSequenceItem(tween: ConstantTween(0.0), weight: 15 / 20),
  ]);

  final List<_SwitcherEntry> _entries = [];
  _SwitcherEntry? _current;
  int _serial = 0;

  @override
  void initState() {
    super.initState();
    _addEntry(widget.child, animate: false);
  }

  @override
  void didUpdateWidget(FadeThroughSwitcher oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (_current != null && Widget.canUpdate(widget.child, _current!.child)) {
      _current!.child = widget.child;
      _rebuildTransition(_current!);
    } else {
      _serial++;
      _addEntry(widget.child, animate: true);
    }
  }

  Widget _wrap(
    Widget child,
    Animation<double> primary,
    Animation<double> secondary,
  ) {
    return FadeTransition(
      opacity: _fadeOut.animate(secondary),
      child: FadeTransition(
        opacity: _fadeIn.animate(primary),
        child: ScaleTransition(
          scale: _scaleIn.animate(primary),
          alignment: Alignment.topCenter,
          child: child,
        ),
      ),
    );
  }

  void _addEntry(Widget child, {required bool animate}) {
    final d = animate ? motionDuration(context, widget.duration) : Duration.zero;
    if (_current != null) {
      if (d == Duration.zero) {
        final dead = _current!;
        _entries.remove(dead);
        dead.dispose();
      } else {
        _current!.secondary
          ..duration = d
          ..forward();
      }
      _current = null;
    }
    final primary = AnimationController(duration: d, vsync: this);
    final secondary = AnimationController(duration: d, vsync: this);
    if (animate && d > Duration.zero) {
      primary.forward();
    } else {
      primary.value = 1;
    }
    final entry = _SwitcherEntry(
      primary: primary,
      secondary: secondary,
      child: child,
      transition: KeyedSubtree.wrap(_wrap(child, primary, secondary), _serial),
    );
    secondary.addStatusListener((status) {
      if (status == AnimationStatus.completed && mounted) {
        setState(() {
          _entries.remove(entry);
          entry.dispose();
        });
      }
    });
    _current = entry;
    _entries.add(entry);
  }

  void _rebuildTransition(_SwitcherEntry entry) {
    entry.transition = KeyedSubtree(
      key: entry.transition.key,
      child: _wrap(entry.child, entry.primary, entry.secondary),
    );
  }

  @override
  void dispose() {
    for (final e in _entries) {
      e.dispose();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Stack(
    alignment: Alignment.topCenter,
    children: [for (final e in _entries) e.transition],
  );
}

// ---------------------------------------------------------------------------
// showSpringDialog — FlClash / prism_ui/dialog.dart critically damped spring
// ---------------------------------------------------------------------------

const _kAlertDuration = Duration(milliseconds: 404);
const _kAlertEntryScale = 1.12;
final _kAlertSpring = SpringCurve(
  SpringDescription.withDurationAndBounce(
    duration: const Duration(milliseconds: 275),
  ),
  seconds: _kAlertDuration.inMicroseconds / Duration.microsecondsPerSecond,
);

Future<T?> showSpringDialog<T>({
  required BuildContext context,
  required WidgetBuilder builder,
  bool barrierDismissible = true,
}) {
  return Navigator.of(context, rootNavigator: true).push<T>(
    _SpringDialogRoute<T>(
      builder: builder,
      barrierDismissible: barrierDismissible,
      barrierLabel: MaterialLocalizations.of(context).modalBarrierDismissLabel,
      disableAnimations: MediaQuery.disableAnimationsOf(context),
    ),
  );
}

class _SpringDialogRoute<T> extends PopupRoute<T> {
  _SpringDialogRoute({
    required this.builder,
    required this.barrierDismissible,
    required this.barrierLabel,
    required this.disableAnimations,
  });

  final WidgetBuilder builder;
  final bool disableAnimations;

  @override
  final bool barrierDismissible;

  @override
  final String? barrierLabel;

  @override
  Color get barrierColor => const Color(0x88000000);

  @override
  Duration get transitionDuration =>
      disableAnimations ? Duration.zero : _kAlertDuration;

  CurvedAnimation? _sprung;
  Animation<double> get _spring => _sprung ??= CurvedAnimation(
    parent: animation!,
    curve: _kAlertSpring,
    reverseCurve: _kAlertSpring.flipped,
  );

  @override
  void dispose() {
    _sprung?.dispose();
    super.dispose();
  }

  @override
  Widget buildModalBarrier() {
    final barrier = ModalBarrier(
      dismissible: barrierDismissible,
      semanticsLabel: barrierLabel,
      barrierSemanticsDismissible: semanticsDismissible,
    );
    if (offstage) return barrier;
    return AnimatedBuilder(
      animation: _spring,
      builder: (_, child) => ColoredBox(
        color: barrierColor.withValues(
          alpha: (barrierColor.a * _spring.value).clamp(0.0, 1.0),
        ),
        child: child,
      ),
      child: barrier,
    );
  }

  @override
  Widget buildPage(
    BuildContext context,
    Animation<double> animation,
    Animation<double> secondaryAnimation,
  ) {
    return Semantics(
      scopesRoute: true,
      explicitChildNodes: true,
      child: SafeArea(child: Builder(builder: builder)),
    );
  }

  @override
  Widget buildTransitions(
    BuildContext context,
    Animation<double> animation,
    Animation<double> secondaryAnimation,
    Widget child,
  ) {
    return _SpringDialogTransition(animation: _spring, child: child);
  }
}

class _SpringDialogTransition extends StatefulWidget {
  const _SpringDialogTransition({required this.animation, required this.child});

  final Animation<double> animation;
  final Widget child;

  @override
  State<_SpringDialogTransition> createState() =>
      _SpringDialogTransitionState();
}

class _SpringDialogTransitionState extends State<_SpringDialogTransition> {
  double? _heldScale;

  double get _scale =>
      _heldScale ??
      _kAlertEntryScale + (1 - _kAlertEntryScale) * widget.animation.value;

  @override
  void initState() {
    super.initState();
    widget.animation.addStatusListener(_handleStatus);
  }

  @override
  void didUpdateWidget(_SpringDialogTransition oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.animation != oldWidget.animation) {
      oldWidget.animation.removeStatusListener(_handleStatus);
      widget.animation.addStatusListener(_handleStatus);
    }
  }

  @override
  void dispose() {
    widget.animation.removeStatusListener(_handleStatus);
    super.dispose();
  }

  void _handleStatus(AnimationStatus status) {
    _heldScale = status == AnimationStatus.reverse ? _scale : null;
  }

  @override
  Widget build(BuildContext context) {
    return AnimatedBuilder(
      animation: widget.animation,
      builder: (_, child) => Opacity(
        opacity: widget.animation.value.clamp(0.0, 1.0),
        child: Transform.scale(scale: _scale, child: child),
      ),
      child: widget.child,
    );
  }
}

// ---------------------------------------------------------------------------
// AnimatedNoticeBar — spring drop-in & smooth collapse banner
// ---------------------------------------------------------------------------

class AnimatedNoticeBar extends StatefulWidget {
  const AnimatedNoticeBar({
    super.key,
    required this.message,
    required this.onDismiss,
  });

  final String? message;
  final VoidCallback onDismiss;

  @override
  State<AnimatedNoticeBar> createState() => _AnimatedNoticeBarState();
}

class _AnimatedNoticeBarState extends State<AnimatedNoticeBar>
    with TickerProviderStateMixin {
  static const _exitDuration = Duration(milliseconds: 170);

  late final AnimationController _drop = AnimationController.unbounded(
    vsync: this,
    value: widget.message != null ? 1 : 0,
  );
  late final AnimationController _fade = AnimationController(
    vsync: this,
    duration: _exitDuration,
    value: widget.message != null ? 1 : 0,
  );
  String? _shown;

  @override
  void initState() {
    super.initState();
    _shown = widget.message;
  }

  @override
  void didUpdateWidget(AnimatedNoticeBar oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.message == oldWidget.message) return;
    if (widget.message != null) {
      _shown = widget.message;
      if (MediaQuery.disableAnimationsOf(context)) {
        _drop.value = 1;
        _fade.value = 1;
      } else {
        _fade.animateTo(1, duration: const Duration(milliseconds: 140));
        _drop
            .animateWith(SpringSimulation(_kBannerDropSpring, _drop.value, 1, 0))
            .then((_) {
              if (mounted && widget.message != null) _drop.value = 1;
            });
      }
    } else {
      if (MediaQuery.disableAnimationsOf(context)) {
        _drop.value = 0;
        _fade.value = 0;
        _shown = null;
      } else {
        _fade.animateTo(0, duration: _exitDuration, curve: Curves.easeIn);
        _drop
            .animateTo(0, duration: _exitDuration, curve: Curves.easeIn)
            .then((_) {
              if (mounted && widget.message == null) {
                setState(() => _shown = null);
              }
            });
      }
    }
  }

  @override
  void dispose() {
    _drop.dispose();
    _fade.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (_shown == null && widget.message == null) {
      return const SizedBox.shrink();
    }
    return AnimatedBuilder(
      animation: Listenable.merge([_drop, _fade]),
      builder: (_, child) {
        final factor = _drop.value.clamp(0.0, 1.15);
        return ClipRect(
          child: Align(
            alignment: Alignment.topCenter,
            heightFactor: math.max(0.0, factor),
            child: Opacity(
              opacity: _fade.value.clamp(0.0, 1.0),
              child: child,
            ),
          ),
        );
      },
      child: Padding(
        padding: const EdgeInsets.only(bottom: 10),
        child: HoverSurface(
          color: const Color(0xff593338),
          radius: 18,
          padding: const EdgeInsets.only(left: 14, right: 4, top: 2, bottom: 2),
          child: Row(
            children: [
              Expanded(child: Text(_shown ?? '')),
              IconButton(
                tooltip: '关闭提示',
                onPressed: widget.onDismiss,
                icon: const Icon(Icons.close, size: 18),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

// ---------------------------------------------------------------------------
// AnimatedEntryList — prism_ui/animated_entries.dart smooth add/remove rows
// ---------------------------------------------------------------------------

class AnimatedEntryList<K> extends StatefulWidget {
  const AnimatedEntryList({
    super.key,
    required this.items,
    required this.keyOf,
    required this.itemBuilder,
  });

  final List<K> items;
  final Object Function(K item) keyOf;
  final Widget Function(BuildContext context, K item, bool leaving) itemBuilder;

  @override
  State<AnimatedEntryList<K>> createState() => _AnimatedEntryListState<K>();
}

class _AnimatedEntryListState<K> extends State<AnimatedEntryList<K>>
    with TickerProviderStateMixin {
  static final _fade = CurveTween(curve: const Interval(0.45, 1));
  static final _size = CurveTween(curve: Curves.easeInOutCubic);

  final _controllers = <Object, AnimationController>{};
  final _leaving = <Object>{};
  late List<K> _entries = List<K>.of(widget.items);

  @override
  void didUpdateWidget(AnimatedEntryList<K> oldWidget) {
    super.didUpdateWidget(oldWidget);
    final duration = motionDuration(context, kEntryDuration);
    final nextKeys = {for (final item in widget.items) widget.keyOf(item)};
    final shownKeys = {
      for (final item in _entries)
        if (!_leaving.contains(widget.keyOf(item))) widget.keyOf(item),
    };

    for (final key in shownKeys) {
      if (!nextKeys.contains(key)) {
        _leave(key, duration);
      }
    }
    for (final key in nextKeys) {
      if (!shownKeys.contains(key)) {
        _enter(key, duration);
      }
    }
    _entries = _keepLeaving(_entries, widget.items);
  }

  List<K> _keepLeaving(List<K> previous, List<K> next) {
    final keys = {for (final item in next) widget.keyOf(item)};
    final before = <Object, List<K>>{};
    var pending = <K>[];
    for (final item in previous) {
      final k = widget.keyOf(item);
      if (!keys.contains(k)) {
        pending.add(item);
      } else if (pending.isNotEmpty) {
        before[k] = pending;
        pending = [];
      }
    }
    return [
      for (final item in next) ...[...?before[widget.keyOf(item)], item],
      ...pending,
    ];
  }

  void _enter(Object key, Duration duration) {
    _leaving.remove(key);
    (_controllers[key] ??= _create(key, 0))
      ..duration = duration
      ..forward();
  }

  void _leave(Object key, Duration duration) {
    if (!_leaving.add(key)) return;
    if (duration == Duration.zero) {
      _leaving.remove(key);
      _controllers.remove(key)?.dispose();
      return;
    }
    (_controllers[key] ??= _create(key, 1))
      ..duration = duration
      ..reverse();
  }

  AnimationController _create(Object key, double value) {
    final c = AnimationController(vsync: this, value: value);
    c.addStatusListener((status) {
      if (status != AnimationStatus.dismissed || !_leaving.remove(key)) return;
      _controllers.remove(key);
      scheduleMicrotask(() {
        c.dispose();
        if (!mounted) return;
        if (widget.items.any((e) => widget.keyOf(e) == key)) return;
        setState(() {
          _entries = [
            for (final item in _entries)
              if (widget.keyOf(item) != key) item,
          ];
        });
      });
    });
    return c;
  }

  @override
  void dispose() {
    for (final c in _controllers.values) {
      c.dispose();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        for (final item in _entries)
          Builder(
            key: ValueKey(widget.keyOf(item)),
            builder: (context) {
              final k = widget.keyOf(item);
              final leaving = _leaving.contains(k);
              final anim = _controllers[k] ?? kAlwaysCompleteAnimation;
              return IgnorePointer(
                ignoring: leaving,
                child: SizeTransition(
                  sizeFactor: anim.drive(_size),
                  alignment: Alignment.topCenter,
                  child: FadeTransition(
                    opacity: anim.drive(_fade),
                    child: widget.itemBuilder(context, item, leaving),
                  ),
                ),
              );
            },
          ),
      ],
    );
  }
}

// ---------------------------------------------------------------------------
// CookieMorph — FlClash MaterialShapes.circle <-> cookie9 / cookie6 morph path
// ---------------------------------------------------------------------------

/// Builds a smooth closed path centered at (0.5, 0.5) inside the unit square
/// that morphs cleanly from a circle ([progress] = 0) into an M3 Expressive
/// rounded cookie with [lobes] lobes ([progress] = 1).
Path cookieMorphPath({
  required int lobes,
  required double progress,
  double depth = 0.056,
  double lobeFullness = -0.15,
  int steps = 180,
}) {
  final p = clampDouble(progress, 0.0, 1.4);
  final path = Path();
  // Negative second harmonic flattens & rounds outer tips like M3 Expressive
  // cookie9Sided / cookie6Sided (rounded star with CornerRounding(0.5)).
  final amp = depth * p;
  final baseR = 0.5 - amp * (1.0 + lobeFullness.abs() * 0.5);
  for (var i = 0; i < steps; i++) {
    final theta = (i * 2 * math.pi) / steps - math.pi / 2;
    final wave =
        math.cos(lobes * theta) + lobeFullness * math.cos(2 * lobes * theta);
    final r = baseR + amp * wave;
    final x = 0.5 + math.cos(theta) * r;
    final y = 0.5 + math.sin(theta) * r;
    if (i == 0) {
      path.moveTo(x, y);
    } else {
      path.lineTo(x, y);
    }
  }
  return path..close();
}
