import 'dart:async';
import 'dart:io';
import 'dart:math';

import 'package:flutter/foundation.dart';

import 'control.dart';

String rate(num bytes, {bool speed = true}) {
  var unit = 0;
  var value = bytes.toDouble();
  while (value >= 1024 && unit < 5) {
    unit++;
    value /= 1024;
  }
  return '${value.toStringAsFixed(unit == 0 || value >= 100 ? 0 : 1)} ${['B', 'KB', 'MB', 'GB', 'TB', 'PB'][unit]}${speed ? '/s' : ''}';
}

class Meter {
  List<double> history = List.filled(61, 0);
  int bytes = 0;
  int revision = 0;
  void update(int total, double seconds) {
    if (seconds <= 0 || total < bytes) {
      history = List.filled(61, 0);
      revision = 0;
    } else {
      history = [...history.skip(1), (total - bytes) / seconds];
      revision++;
    }
    bytes = total;
  }
}

class Model extends ChangeNotifier {
  final Control io;
  Model(this.io);
  Json prefs = {}, _snapshot = {};
  Map<String, Json> _byId = {};
  Json get snapshot => _snapshot;
  set snapshot(Json value) {
    _snapshot = value;
    final rows = value['tunnel']?['endpoints'] as List? ?? [];
    _byId = {for (final row in rows.cast<Json>()) row['id'] as String: row};
  }

  List<String> profiles = [], legacy = [];
  List<Json> services = [];
  Set<String> disabled = {};
  Map<String, int> ports = {};
  final up = Meter(), down = Meter();
  String? selected, lease, owner, notice;
  bool busy = false, online = false, initialized = false;
  int page = 0;
  Timer? timer;
  final duration = Stopwatch(), sampling = Stopwatch();
  bool get mine => lease != null && owner == selected;
  bool inUse(String id) =>
      owner == id ||
      (snapshot['profileId'] == id &&
          (snapshot['leases'] as List?)?.isNotEmpty == true);
  bool get shared =>
      selected != null &&
      selected == snapshot['profileId'] &&
      (snapshot['leases'] as List?)?.isNotEmpty == true;
  Json get tunnel => shared ? snapshot['tunnel'] : {};
  Json? endpoint(String id) => shared ? _byId[id] : null;
  String get title => ['仪表盘', '服务映射', '配置', '设置'][page];
  String get state => !online
      ? '后台离线'
      : shared
      ? tunnel['state'] == 'reconnecting'
            ? '重连中'
            : mine
            ? '已连接'
            : '共享中'
      : '未连接';
  int source(Json s) =>
      (s['sourcePort'] ?? 0) > 0 ? s['sourcePort'] : s['defaultLocalPort'];
  int get selectedCount =>
      services.where((s) => !disabled.contains(s['id'])).length;
  int get mappedCount =>
      shared ? _byId.values.where((e) => (e['port'] ?? 0) > 0).length : 0;

  // RTT belongs to the transport lane, which several services can share.
  int? serviceRtt(Json service, Json? ep) {
    if (ep?['state'] != 'ready' || (ep?['port'] ?? 0) <= 0) return null;
    final lane = tunnel['lanes']?[ep?['lane'] ?? service['lane']];
    final ms = lane?['rttMs'];
    return lane?['state'] == 'online' && ms is int && ms >= 0 ? ms : null;
  }

  String get latency {
    final samples = services
        .map((s) => serviceRtt(s, endpoint(s['id'])))
        .whereType<int>()
        .toList();
    if (samples.isEmpty) return '—';
    final low = samples.reduce(min), high = samples.reduce(max);
    return low == high ? '$low ms' : '$low–$high ms';
  }

  String mappingState(Json service, Json? ep) {
    final rtt = serviceRtt(service, ep);
    final status = switch (ep?['state']) {
      'ready' => (ep?['references'] ?? 0) > 1 ? '共享中' : '已映射',
      'standby' => '按需连接',
      'connecting' => '连接中',
      'reconnecting' => '重连中',
      'PORT_IN_USE' => '端口占用',
      'UNAVAILABLE' => '不可用',
      _ => disabled.contains(service['id']) ? '未启用' : '未映射',
    };
    return rtt == null ? status : '$status  ·  隧道 $rtt ms';
  }

  String get elapsed {
    final t = mine ? duration.elapsed : Duration.zero;
    return [
      t.inHours,
      t.inMinutes % 60,
      t.inSeconds % 60,
    ].map((v) => v.toString().padLeft(2, '0')).join(':');
  }

  void navigate(int index) {
    page = index;
    notice = null;
    notifyListeners();
  }

  void message(String? text) {
    notice = text;
    notifyListeners();
  }

  void setPref(String key, bool value) {
    prefs[key] = value;
    try {
      io.save(prefs);
    } catch (_) {
      notice = '无法保存设置';
    }
    notifyListeners();
  }

  Future<void> run(Future<void> Function() fn, {bool quiet = false}) async {
    if (busy) {
      if (quiet) return;
      await _done?.future;
      if (busy) return;
    }
    busy = true;
    final done = _done = Completer<void>();
    if (!quiet) {
      notice = null;
      notifyListeners();
    }
    try {
      await fn();
    } catch (e) {
      final code = e is Fault ? e.reason : 'PROFILE_IO';
      if (code == 'OFFLINE' || code == 'UNTRUSTED') {
        online = false;
      }
      notice = errors[code] ?? '操作失败，请检查网络与服务状态。';
    } finally {
      busy = false;
      done.complete();
      notifyListeners();
    }
  }

  Completer<void>? _done;
  static const errors = {
    'PROFILE_IO': '读取或保存配置失败，请检查本机存储权限。',
    'OFFLINE': '无法连接转发核心，请检查程序是否完整。',
    'UNTRUSTED': '后台版本不匹配，请退出旧版 HTunnel 和 HMCL 后重试。',
    'PROFILE_BUSY': '请先断开当前配置，并检查 HMCL 是否正在使用它。',
    'PROFILE_EXISTS': '配置名称已存在，请更换名称。',
    'PROFILE_NOT_FOUND': '该配置已不存在，请刷新配置列表。',
    'PROFILE_EXTRA_FILES': '配置目录中有其他文件，请先移出后再删除。',
    'METHOD_NOT_FOUND': '当前后台版本不支持删除，请使用新版客户端附带的后台。',
    'INVALID_INVITE': '配置链接无效，请重新选择文件或粘贴完整链接。',
    'INVALID_PARAMS': '检查配置名或端口，名称限 1–40 个汉字、字母、数字、下划线或短横线。',
    'PORT_IN_USE': '本地端口已占用，请修改端口后再试。',
    'REGISTRATION_REJECTED': '登记失败，请向服主确认配置有效。',
    'AUTH_DENIED': '设备或配置未获授权。',
    'HOST_KEY_MISMATCH': '服务端身份不匹配，已停止连接。',
    'UNLOCK_FAILED': '无法读取设备密钥，请检查系统密钥库。',
    'EMPTY': '请至少选择一个服务。',
    'DUPLICATE': '同一协议不能使用重复的端口。',
  };
  Future<void> init() async {
    await run(() async {
      await io.init();
      prefs = io.read();
      initialized = true;
      await refresh();
    });
    if (initialized) {
      timer = Timer.periodic(
        const Duration(seconds: 1),
        (_) => run(refresh, quiet: true),
      );
    }
  }

  Future<void> list() async {
    final out = await io.call('profile.list');
    profiles = List<String>.from(out['profiles']);
    legacy = List<String>.from(out['legacy'] ?? []);
  }

  Future<void> deleteProfile(String id) async {
    if (inUse(id)) throw const Fault('PROFILE_BUSY');
    if (!profiles.contains(id)) throw const Fault('PROFILE_NOT_FOUND');
    await io.call('profile.delete', {'profileId': id, 'confirm': true});
    profiles = profiles.where((name) => name != id).toList();
    legacy = legacy.where((name) => name != id).toList();
    if (prefs['Last'] == id) {
      prefs['Last'] = '';
      try {
        io.save(prefs);
      } catch (_) {
        notice = '配置已删除，但未能清除上次连接记录。';
      }
    }
    if (selected == id) {
      selected = null;
      services = [];
      ports = {};
      disabled = {};
      up.update(0, 0);
      down.update(0, 0);
      sampling
        ..stop()
        ..reset();
      if (profiles.isNotEmpty) {
        select(profiles.contains(owner) ? owner! : profiles.first);
      }
    }
    page = 2;
  }

  bool first = true;
  Future<void> refresh() async {
    final s = await io.call('status.get');
    await list();
    if (!online && notice == errors['OFFLINE']) notice = null;
    online = true;
    if (lease != null &&
        !(s['leases'] as List).any((e) => e['leaseId'] == lease)) {
      lease = owner = null;
      duration.stop();
      notice = '连接已释放';
    }
    final same = shared && s['daemonId'] == snapshot['daemonId'];
    snapshot = s;
    if (first) {
      first = false;
      if (profiles.isNotEmpty) {
        select(
          profiles.contains(prefs['Last']) ? prefs['Last'] : profiles.first,
        );
        if (prefs['AutoConnect'] == true &&
            selected == prefs['Last'] &&
            !legacy.contains(selected)) {
          await toggle();
          return;
        }
      }
    }
    if (shared && tunnel['services'] != null) {
      services = (tunnel['services'] as List).cast<Json>();
    }
    final sec = same && shared ? sampling.elapsedMicroseconds / 1e6 : 0.0;
    if (sec == 0 || sec >= .6) {
      up.update(tunnel['uploadedBytes'] ?? 0, sec);
      down.update(tunnel['downloadedBytes'] ?? 0, sec);
      sampling
        ..reset()
        ..start();
    }
  }

  void select(String id) {
    if (!profiles.contains(id)) throw const Fault('INVALID_PARAMS');
    final cfg = io.read(id);
    selected = id;
    // Avalonia's local files use PascalCase, unlike IPC snapshots.
    services = (cfg['Services'] as List? ?? [])
        .cast<Json>()
        .map(
          (s) =>
              s.map((k, v) => MapEntry(k[0].toLowerCase() + k.substring(1), v)),
        )
        .toList();
    ports = Map<String, int>.from(cfg['Ports'] ?? {});
    disabled = Set<String>.from(cfg['Disabled'] ?? []);
    up.update(0, 0);
    down.update(0, 0);
    sampling
      ..stop()
      ..reset();
    page = 0;
  }

  void persist() {
    if (selected == null) return;
    io.save({
      'Services': services
          .map(
            (s) => s.map(
              (k, v) => MapEntry(k[0].toUpperCase() + k.substring(1), v),
            ),
          )
          .toList(),
      'Ports': ports,
      'Disabled': disabled.toList(),
    }, selected);
  }

  void edit(void Function() change) {
    change();
    try {
      persist();
      notice = null;
    } catch (_) {
      notice = errors['PROFILE_IO'];
    }
    notifyListeners();
  }

  Future<void> register(String name, String url) async {
    if (profiles.any((e) => e.toLowerCase() == name.toLowerCase())) {
      throw const Fault('PROFILE_EXISTS');
    }
    if (!RegExp(r'^[a-zA-Z0-9_\u3400-\u9fff-]{1,40}$').hasMatch(name)) {
      throw const Fault('INVALID_PARAMS');
    }
    await io.call('profile.import', {'profileId': name, 'invite': url});
    await list();
    select(name);
    if ((snapshot['leases'] as List?)?.isNotEmpty == true) {
      notice = '已导入，请断开当前配置后连接。';
      return;
    }
    await load();
  }

  Future<void> load() async {
    final data = await io.call('profile.unlock', {'profileId': selected});
    services = (data['services'] as List).cast<Json>();
    persist();
  }

  Future<void> toggle() async {
    if (mine) {
      await io.call('session.release', {'leaseId': lease});
      lease = owner = null;
      duration.stop();
    } else {
      if (lease != null) throw const Fault('PROFILE_BUSY');
      await load();
      final need = <String>[], used = <String>{};
      for (final s in services) {
        if (disabled.contains(s['id'])) continue;
        final port = ports[s['id']] ?? source(s);
        if (port < 1 || port > 65535) throw const Fault('INVALID_PARAMS');
        if (!used.add('${s['protocol']}:$port')) throw const Fault('DUPLICATE');
        need.add(s['id']);
      }
      if (need.isEmpty) throw const Fault('EMPTY');
      final grant = await io.call('session.acquire', {
        'requestId':
            '${DateTime.now().microsecondsSinceEpoch}-${Random().nextInt(100000)}',
        'profileId': selected,
        'required': need,
        if (!Platform.isWindows) 'ports': ports,
      });
      lease = grant['leaseId'];
      owner = selected;
      duration
        ..reset()
        ..start();
      prefs['Last'] = selected;
      io.save(prefs);
    }
    await refresh();
  }

  Future<void> close() async {
    timer?.cancel();
    if (busy) await _done?.future;
    if (lease != null) {
      try {
        await io.call('session.release', {'leaseId': lease});
      } catch (_) {}
    }
    io.close();
  }
}
