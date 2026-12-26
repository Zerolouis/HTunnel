import 'dart:async';
import 'dart:convert';
import 'dart:ffi';
import 'dart:io';
import 'dart:isolate';
import 'dart:math';

import 'package:ffi/ffi.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

typedef Json = Map<String, dynamic>;
bool get mobile => Platform.isAndroid || Platform.isIOS;

class Fault implements Exception {
  final String reason;
  const Fault(this.reason);
}

String _mobileRequest(String data) {
  final lib = Platform.isIOS
      ? DynamicLibrary.process()
      : DynamicLibrary.open('libhtunnel.so');
  final request = lib
      .lookupFunction<
        Pointer<Utf8> Function(Pointer<Utf8>),
        Pointer<Utf8> Function(Pointer<Utf8>)
      >('HTRequest');
  final release = lib
      .lookupFunction<
        Void Function(Pointer<Utf8>),
        void Function(Pointer<Utf8>)
      >('HTFree');
  final input = data.toNativeUtf8();
  try {
    final output = request(input);
    try {
      return output.toDartString();
    } finally {
      release(output);
    }
  } finally {
    malloc.free(input);
  }
}

class Control {
  Process? _process;
  StreamIterator<String>? _lines;
  late final String root;
  Future<void> init() async {
    root = Platform.isWindows
        ? p.join(Platform.environment['USERPROFILE']!, '.htunnel')
        : p.join((await getApplicationSupportDirectory()).path, 'HTunnel');
    await Directory(root).create(recursive: true);
  }

  Future<String> _secret(bool create) async {
    const storage = FlutterSecureStorage();
    const key = 'htunnel.identity.v1';
    var value = await storage.read(key: key);
    if (value == null) {
      if (!create) throw const Fault('UNLOCK_FAILED');
      final rng = Random.secure();
      value = base64Url.encode(List.generate(32, (_) => rng.nextInt(256)));
      await storage.write(key: key, value: value);
      if (await storage.read(key: key) != value) {
        throw const Fault('UNLOCK_FAILED');
      }
    }
    return value;
  }

  Future<String> _desktop(String body) async {
    if (_process == null) {
      final path = p.join(
        p.dirname(Platform.resolvedExecutable),
        Platform.isWindows ? 'htunnel-ui.exe' : 'htunnel-ui',
      );
      final child = await Process.start(
        path,
        [],
        workingDirectory: p.dirname(path),
      );
      _process = child;
      child.stderr.drain<void>();
      _lines = StreamIterator(
        child.stdout.transform(utf8.decoder).transform(const LineSplitter()),
      );
    }
    _process!.stdin.writeln(body);
    await _process!.stdin.flush();
    if (!await _lines!.moveNext()) throw const Fault('OFFLINE');
    return _lines!.current;
  }

  Future<Json> call(String method, [Json args = const {}]) async {
    final record = <String, dynamic>{'method': method, 'params': args};
    if (!Platform.isWindows) {
      record['root'] = p.join(root, 'profiles');
      if (method == 'profile.unlock' || method == 'profile.import') {
        record['secret'] = await _secret(method == 'profile.import');
      }
    }
    final body = jsonEncode(record);
    late Json reply;
    try {
      final raw =
          await (mobile
                  ? Isolate.run(() => _mobileRequest(body))
                  : _desktop(body))
              .timeout(const Duration(seconds: 45));
      reply = jsonDecode(raw) as Json;
    } catch (_) {
      close();
      throw const Fault('OFFLINE');
    }
    if (reply['error'] != null) throw Fault(reply['error']);
    return reply['result'] as Json;
  }

  void close() {
    _lines?.cancel();
    _process?.stdin.close().catchError((_) {});
    _lines = null;
    _process = null;
  }

  File _file(String? name) {
    if (name == null) return File(p.join(root, 'preferences.json'));
    if (!RegExp(r'^[a-zA-Z0-9_\u3400-\u9fff-]{1,40}$').hasMatch(name)) {
      throw const Fault('INVALID_PARAMS');
    }
    final dir = p.join(root, 'profiles', name);
    if (FileSystemEntity.typeSync(dir, followLinks: false) !=
        FileSystemEntityType.directory) {
      throw const Fault('PROFILE_IO');
    }
    return File(p.join(dir, 'desktop.json'));
  }

  Json read([String? name]) {
    final f = _file(name);
    if (!f.existsSync()) return {};
    if (FileSystemEntity.isLinkSync(f.path) || f.lengthSync() > 262144) {
      throw const Fault('PROFILE_IO');
    }
    return jsonDecode(f.readAsStringSync()) as Json;
  }

  void save(Json data, [String? name]) {
    final dest = _file(name);
    final tmp = File('${dest.path}.$pid.tmp');
    tmp.createSync(exclusive: true);
    try {
      tmp.writeAsStringSync(jsonEncode(data), flush: true);
      tmp.renameSync(dest.path);
    } finally {
      if (tmp.existsSync()) tmp.deleteSync();
    }
  }
}
