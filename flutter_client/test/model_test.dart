import 'package:flutter_test/flutter_test.dart';
import 'package:htunnel/control.dart';
import 'package:htunnel/model.dart';

class Fixture extends Control {
  Json data = {
    'Services': [
      {
        'Id': 'game',
        'Name': 'Game',
        'Protocol': 'tcp',
        'DefaultLocalPort': 1,
        'SourcePort': 25565,
      },
    ],
    'Ports': {'game': 25570},
    'Disabled': <String>[],
  };
  @override
  Json read([String? name]) => name == null ? {} : data;
  @override
  void save(Json data, [String? name]) {
    if (name != null) this.data = data;
  }
}

void main() {
  test('read Avalonia mapping and write PascalCase for both clients', () {
    final fixture = Fixture();
    final model = Model(fixture);
    model.profiles = ['example'];
    model.select('example');
    expect(model.source(model.services.single), 25565);
    expect(model.ports['game'], 25570);
    model.edit(() {
      model.ports['game'] = 25571;
      model.disabled.add('game');
    });
    expect(fixture.data['Services'].single['SourcePort'], 25565);
    expect(fixture.data['Ports']['game'], 25571);
    expect(fixture.data['Disabled'], ['game']);
  });
  test('reset samples on reconnect and counter rollback', () {
    final meter = Meter();
    meter.update(501, 0);
    meter.update(2501, 2);
    expect(meter.history.last, 1000);
    meter.update(1, 1);
    expect(meter.history.every((x) => x == 0), isTrue);
    meter.update(512, 1);
    meter.update(5111, 0);
    expect(meter.history.last, 0);
  });
  test(
    'reject invalid configuration names before contacting a backend',
    () async {
      final model = Model(Fixture());
      await expectLater(
        model.register('../other', ''),
        throwsA(
          isA<Fault>().having((e) => e.reason, 'reason', 'INVALID_PARAMS'),
        ),
      );
    },
  );
}
