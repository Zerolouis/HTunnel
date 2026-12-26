import 'dart:io';
import 'dart:math';
import 'dart:ui' as ui;

import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:htunnel/main.dart';
import 'package:htunnel/control.dart';
import 'package:htunnel/model.dart';
import 'package:material_ui/material_ui.dart';

void main() {
  test('only mapped, ready services contribute to tunnel latency', () {
    final model = Model(Control())..selected = 'demo';
    expect(model.latency, '—');
    expect(model.mappedCount, 0);
    model.services = [
      {'id': 'a', 'lane': 'bulk'},
      {'id': 'b', 'lane': 'bulk'},
      {'id': 'c', 'lane': 'other'},
      {'id': 'd', 'lane': 'other'},
    ];
    model.disabled = {'b', 'old'};
    final endpoints = [
      {'id': 'a', 'port': 2345, 'state': 'ready'},
      {'id': 'c', 'port': 2346, 'state': 'reconnecting'},
      {'id': 'd', 'state': 'PORT_IN_USE'},
    ];
    model.snapshot = {
      'profileId': 'demo',
      'leases': [
        {'leaseId': 'shared'},
      ],
      'tunnel': {
        'endpoints': endpoints,
        'lanes': {
          'game': {'state': 'online', 'rttMs': 98},
          'bulk': {'state': 'online', 'rttMs': 14},
          'other': {'state': 'online', 'rttMs': 23},
        },
      },
    };
    expect(model.selectedCount, 3);
    expect(model.mappedCount, 2);
    expect(model.latency, '14 ms');
    expect(model.mappingState(model.services[1], null), '未启用');
    expect(model.mappingState(model.services[2], endpoints[1]), '重连中');
    expect(model.mappingState(model.services[3], endpoints[2]), '端口占用');
    endpoints[1]['state'] = 'ready';
    expect(model.latency, '14–23 ms');
    model.selected = 'different';
    expect(model.latency, '—');
    expect(model.mappedCount, 0);
  });

  testWidgets('responsive dashboard and navigation', (tester) async {
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetDevicePixelRatio);
    addTearDown(tester.view.resetPhysicalSize);
    const capture = bool.fromEnvironment('CAPTURE');
    if (capture) {
      await tester.runAsync(() async {
        for (final item in {
          'Microsoft YaHei UI': r'C:\Windows\Fonts\msyh.ttc',
          'MaterialIcons':
              '${Platform.environment['FLUTTER_ROOT']}/bin/cache/artifacts/material_fonts/MaterialIcons-Regular.otf',
        }.entries) {
          final font = FontLoader(item.key);
          font.addFont(
            Future.value(
              ByteData.sublistView(File(item.value).readAsBytesSync()),
            ),
          );
          await font.load();
        }
      });
    }
    final model = Model(Control());
    model.online = true;
    model.profiles = ['生存联机', '备用服'];
    model.selected = model.owner = '生存联机';
    model.lease = 'test';
    model.services = [
      {
        'id': 'mc-main',
        'name': 'Minecraft 生存服',
        'sourcePort': 25565,
        'protocol': 'tcp',
        'lane': 'game',
      },
      {
        'id': 'voice',
        'name': 'TeamSpeak 语音',
        'sourcePort': 9987,
        'protocol': 'udp',
        'lane': 'voice',
      },
      {
        'id': 'files',
        'name': '文件同步',
        'sourcePort': 8384,
        'protocol': 'tcp',
        'lane': 'bulk',
      },
    ];
    model.snapshot = {
      'profileId': model.selected,
      'leases': [
        {'leaseId': 'test'},
      ],
      'tunnel': {
        'state': 'online',
        'tcpFlows': 1,
        'udpFlows': 1,
        'lanes': {
          'game': {'state': 'online', 'rttMs': 28},
          'voice': {'state': 'online', 'rttMs': 31},
        },
        'endpoints': [
          for (final s in model.services)
            {
              'id': s['id'],
              'port': s['sourcePort'],
              'state': s['id'] == 'files' ? 'standby' : 'ready',
            },
        ],
      },
    };
    final rand = Random(12);
    for (int i = 0; i < 60; i++) {
      model.up.update(model.up.bytes + rand.nextInt(32000) + 4000, 1);
      model.down.update(model.down.bytes + rand.nextInt(512000) + 100000, 1);
    }
    final key = GlobalKey();
    tester.view.physicalSize = const Size(1140, 710);
    await tester.pumpWidget(
      RepaintBoundary(key: key, child: HTunnel(model, () {})),
    );
    await tester.runAsync(() async {
      await precacheImage(
        const AssetImage("assets/htunnel.png"),
        tester.element(find.byType(Scaffold)),
      );
    });
    Future<void> screenshot(String name) async {
      final node =
          key.currentContext!.findRenderObject()! as RenderRepaintBoundary;
      await tester.runAsync(() async {
        final shot = await node.toImage();
        final bytes = await shot.toByteData(format: ui.ImageByteFormat.png);
        final file = File('../dist/flutter/$name.png');
        file.parent.createSync(recursive: true);
        file.writeAsBytesSync(bytes!.buffer.asUint8List());
        shot.dispose();
      });
    }

    for (final w in [1140, 2560, 1024, 800, 600, 390, 320]) {
      tester.view.physicalSize = Size(
        w.toDouble(),
        w < 600
            ? 844
            : w == 1140
            ? 810
            : 710,
      );
      await tester.pump(const Duration(milliseconds: 300));
      expect(tester.takeException(), isNull, reason: 'width $w');
      expect(find.text('文件同步'), findsOneWidget);
      expect(find.text('按需连接'), findsOneWidget);
      expect(find.text('已映射  ·  隧道 31 ms'), findsOneWidget);
      expect(find.text('28–31 ms'), findsOneWidget);
      if (w == 1140) {
        expect(find.text('3 / 3'), findsOneWidget);
        expect(find.text('3 个'), findsOneWidget);
      }
      if (capture && [1140, 390].contains(w)) {
        await screenshot('preview-$w');
        if (w == 1140) {
          model.navigate(2);
          await tester.pump();
          await tester.pump(const Duration(milliseconds: 350));
          await screenshot('profile-delete');
          model.navigate(0);
          await tester.pump();
          await tester.pump(const Duration(milliseconds: 350));
        }
      }
    }
    for (final name in ['映射', '配置', '设置', '仪表盘']) {
      await tester.tap(find.text(name).last);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 300));
      expect(tester.takeException(), isNull);
      expect(model.title, name == '映射' ? '服务映射' : name);
    }
    await tester.pumpWidget(const SizedBox());
  });
}
