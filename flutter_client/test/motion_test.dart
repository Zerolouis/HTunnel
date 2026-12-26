import 'package:flutter/gestures.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:htunnel/charts.dart';
import 'package:htunnel/control.dart';
import 'package:htunnel/main.dart';
import 'package:htunnel/model.dart';
import 'package:htunnel/motion.dart';
import 'package:material_ui/material_ui.dart';

void main() {
  testWidgets('Bloom Power button and GlowBackdrop settle cleanly on toggle', (
    tester,
  ) async {
    var active = false;
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: StatefulBuilder(
            builder: (_, setState) => Stack(
              children: [
                Positioned.fill(child: GlowBackdrop(running: active)),
                Center(
                  child: Power(
                    active ? '断开' : '连接',
                    active,
                    () => setState(() => active = !active),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );

    expect(find.text('连接'), findsOneWidget);
    await tester.tap(find.text('连接'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 220));
    expect(tester.takeException(), isNull);
    await tester.pumpAndSettle();
    expect(find.text('断开'), findsOneWidget);
    expect(tester.binding.hasScheduledFrame, isFalse);

    // Toggle back to disconnected
    await tester.tap(find.text('断开'));
    await tester.pumpAndSettle();
    expect(find.text('连接'), findsOneWidget);
    expect(tester.binding.hasScheduledFrame, isFalse);
  });

  testWidgets('Sidebar, FloatingPillDock drag, and NoticeBar settle cleanly', (
    tester,
  ) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(1140, 720);
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final model = Model(Control())
      ..online = true
      ..profiles = ['默认配置']
      ..selected = '默认配置';

    await tester.pumpWidget(HTunnel(model, () {}));
    await tester.pumpAndSettle();

    // Desktop sidebar navigation with stretching indicator
    await tester.tap(find.text('配置').first);
    await tester.pumpAndSettle();
    expect(model.page, 2);

    // Show and dismiss notice banner with spring drop
    model.message('测试提示信息');
    await tester.pumpAndSettle();
    expect(find.text('测试提示信息'), findsOneWidget);
    await tester.tap(find.byTooltip('关闭提示'));
    await tester.pumpAndSettle();
    expect(find.text('测试提示信息'), findsNothing);

    // Resize below 800px breakpoint to animate sidebar out & dock in
    tester.view.physicalSize = const Size(480, 780);
    await tester.pumpAndSettle();
    expect(find.byType(FloatingPillDock), findsOneWidget);

    // Drag across floating dock to switch tabs (from 配置 to 设置)
    final start = tester.getCenter(find.text('配置').last);
    final end = tester.getCenter(find.text('设置').last);
    final gesture = await tester.startGesture(
      start,
      kind: PointerDeviceKind.touch,
    );
    await tester.pump(const Duration(milliseconds: 30));
    await gesture.moveTo(Offset.lerp(start, end, 0.5)!);
    await tester.pump(const Duration(milliseconds: 30));
    await gesture.moveTo(end);
    await tester.pump(const Duration(milliseconds: 60));
    await gesture.up();
    await tester.pumpAndSettle();
    expect(model.page, 3);
    expect(tester.takeException(), isNull);
  });

  testWidgets('Chart smooths incremental updates and stops ticking at rest', (
    tester,
  ) async {
    final meter = Meter();
    late StateSetter rebuild;
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: StatefulBuilder(
            builder: (_, setState) {
              rebuild = setState;
              return SizedBox(
                width: 280,
                height: 180,
                child: Chart(meter, upload: false),
              );
            },
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
    expect(tester.binding.hasScheduledFrame, isFalse);

    rebuild(() => meter.update(64 * 1024, 1));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 120));
    expect(tester.takeException(), isNull);
    await tester.pumpAndSettle();
    expect(tester.binding.hasScheduledFrame, isFalse);
  });
}
