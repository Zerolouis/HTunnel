import 'package:flutter_test/flutter_test.dart';
import 'package:htunnel/main.dart';
import 'package:htunnel/control.dart';
import 'package:htunnel/model.dart';
import 'package:material_ui/material_ui.dart';

class FakeControl extends Control {
  final deleted = <String>[];
  Json preferences = {};
  bool deny = false;
  @override
  Json read([String? name]) => {};
  @override
  void save(Json data, [String? name]) {
    preferences = Json.of(data);
  }

  @override
  Future<Json> call(String method, [Json args = const {}]) async {
    expect(method, 'profile.delete');
    expect(args['confirm'], true);
    if (deny) throw const Fault('PROFILE_BUSY');
    deleted.add(args['profileId']);
    return {'deleted': true};
  }
}

void main() {
  testWidgets('cancel, delete selected, then delete last profile', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(360, 780);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    final io = FakeControl();
    final m = Model(io)
      ..online = true
      ..profiles = ['生存', '备用']
      ..prefs = {'Last': '生存', 'AutoConnect': true}
      ..select('生存')
      ..navigate(2);
    await tester.pumpWidget(HTunnel(m, () {}));
    Future<void> tap(Finder finder) async {
      await tester.tap(finder);
      await tester.pumpAndSettle();
    }

    await tap(find.byTooltip('删除配置「生存」'));
    expect(find.text('删除本机配置？'), findsOneWidget);
    await tap(find.text('取消'));
    expect(io.deleted, isEmpty);
    expect(m.page, 2);
    await tap(find.byTooltip('删除配置「生存」'));
    await tap(find.text('确认删除'));
    expect(io.deleted, ['生存']);
    expect(m.selected, '备用');
    expect(io.preferences['Last'], '');
    expect(m.page, 2);
    await tap(find.byTooltip('删除配置「备用」'));
    await tap(find.text('确认删除'));
    expect(m.selected, isNull);
    expect(m.profiles, isEmpty);
    expect(m.ports, isEmpty);
    expect(m.services, isEmpty);
    expect(find.text('导入配置'), findsOneWidget);
    expect(io.deleted, ['生存', '备用']);
  });
  test('reject shared lease and recheck when backend reports busy', () async {
    final io = FakeControl();
    final m = Model(io)
      ..profiles = ['A', 'B']
      ..select('A')
      ..snapshot = {
        'profileId': 'B',
        'leases': [{}],
      };
    await m.run(() => m.deleteProfile('B'));
    expect(io.deleted, isEmpty);
    expect(m.profiles, ['A', 'B']);
    m.snapshot = {};
    io.deny = true;
    await m.run(() => m.deleteProfile('A'));
    expect(m.profiles, ['A', 'B']);
    expect(m.selected, 'A');
    expect(m.notice, Model.errors['PROFILE_BUSY']);
    io.deny = false;
    await m.run(() => m.deleteProfile('B'));
    expect(m.selected, 'A');
    expect(m.profiles, ['A']);
  });
}
