import 'dart:io';

import 'package:flutter/services.dart';

import 'package:material_ui/material_ui.dart';
import 'package:window_manager/window_manager.dart';
import 'package:tray_manager/tray_manager.dart';

import 'control.dart';
import 'model.dart';
import 'screen.dart';
import 'charts.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  final model = Model(Control());
  if (!mobile) {
    await windowManager.ensureInitialized();
    await windowManager.setMinimumSize(const Size(410, 540));
    if (!Platform.isMacOS) {
      await windowManager.setTitleBarStyle(TitleBarStyle.hidden);
    }
  }
  final shell = Shell(model);
  if (Platform.isAndroid) {
    const channel = MethodChannel('htunnel/forwarding');
    bool active = false;
    model.addListener(() async {
      if (active == (model.lease != null)) return;
      active = model.lease != null;
      try {
        await channel.invokeMethod<void>(active ? 'start' : 'stop');
      } on PlatformException {
        if (active) model.message('后台转发不可用，请保持 HTunnel 在前台。');
      }
    });
  }
  runApp(HTunnel(model, shell.exit));
  if (!mobile) await shell.install();
  await model.init();
}

class HTunnel extends StatelessWidget {
  final Model model;
  final VoidCallback exit;
  const HTunnel(this.model, this.exit, {super.key});
  @override
  Widget build(BuildContext context) => MaterialApp(
    title: 'HTunnel',
    debugShowCheckedModeBanner: false,
    theme: ThemeData(
      useMaterial3: true,
      brightness: Brightness.dark,
      fontFamily: Platform.isWindows ? 'Microsoft YaHei UI' : null,
      scaffoldBackgroundColor: const Color(0xff131416),
      colorScheme:
          ColorScheme.fromSeed(
            seedColor: blue,
            brightness: Brightness.dark,
          ).copyWith(
            primary: const Color(0xff94bcff),
            surface: panel,
            primaryContainer: const Color(0xff254a80),
          ),
      splashFactory: InkRipple.splashFactory,
      dialogTheme: DialogThemeData(
        backgroundColor: const Color(0xff24272c),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(26)),
      ),
      snackBarTheme: SnackBarThemeData(
        behavior: SnackBarBehavior.floating,
        backgroundColor: const Color(0xff2c313a),
        contentTextStyle: const TextStyle(color: Colors.white, fontSize: 13),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(16)),
      ),
      tooltipTheme: TooltipThemeData(
        waitDuration: const Duration(milliseconds: 420),
        decoration: BoxDecoration(
          color: const Color(0xff2f343d),
          borderRadius: BorderRadius.circular(10),
          border: Border.all(color: const Color(0xff424752)),
        ),
        textStyle: const TextStyle(color: Colors.white, fontSize: 12),
      ),
      inputDecorationTheme: InputDecorationTheme(
        filled: true,
        fillColor: const Color(0xff303237),
        border: OutlineInputBorder(
          borderRadius: BorderRadius.circular(17),
          borderSide: BorderSide.none,
        ),
      ),
    ),
    home: Screen(model, exit),
  );
}

class Shell with WindowListener, TrayListener {
  final Model m;
  bool exiting = false, tray = false;
  String? last;
  Shell(this.m);
  Future<void> install() async {
    windowManager.addListener(this);
    await windowManager.setPreventClose(true);
    try {
      await trayManager.setIcon(
        Platform.isWindows ? 'assets/htunnel.ico' : 'assets/htunnel.png',
      );
      tray = true;
      trayManager.addListener(this);
      m.addListener(menu);
      await menu();
    } catch (_) {
      tray = false;
    }
  }

  Future<void> menu() async {
    final key = '${m.profiles}|${m.owner}|${m.state}';
    if (!tray || key == last) return;
    last = key;
    try {
      // The Linux AppIndicator backend exposes menus, but no tooltip API.
      if (!Platform.isLinux) {
        await trayManager.setToolTip('HTunnel · ${m.state}');
      }
      await trayManager.setContextMenu(
        Menu(
          items: [
            MenuItem(key: 'open', label: '打开 HTunnel'),
            MenuItem.separator(),
            if (m.owner != null)
              MenuItem(key: 'stop', label: '断开 · ${m.owner}')
            else
              for (final id in m.profiles)
                MenuItem(key: 'go:$id', label: '连接 · $id'),
            MenuItem(key: 'profiles', label: '配置管理'),
            MenuItem.separator(),
            MenuItem(key: 'exit', label: '退出 HTunnel'),
          ],
        ),
      );
    } catch (_) {
      tray = false;
    }
  }

  Future<void> reveal() async {
    await windowManager.show();
    if (await windowManager.isMinimized()) await windowManager.restore();
    await windowManager.focus();
  }

  @override
  void onTrayIconMouseDown() => reveal();
  @override
  void onTrayIconRightMouseDown() => trayManager.popUpContextMenu();
  @override
  void onTrayMenuItemClick(MenuItem menuItem) async {
    final id = menuItem.key ?? '';
    if (id == 'exit') {
      exit();
      return;
    }
    if (id == 'stop' || id.startsWith('go:')) {
      await m.run(() async {
        final target = id == 'stop' ? m.owner : id.substring(3);
        if (target == null || m.owner != null && m.owner != target) {
          throw const Fault('PROFILE_BUSY');
        }
        if (m.legacy.contains(target)) {
          m.navigate(2);
          throw const Fault('UNLOCK_FAILED');
        }
        m.select(target);
        await m.toggle();
      });
      if (m.notice != null) reveal();
    } else {
      if (id == 'profiles') m.navigate(2);
      reveal();
    }
  }

  @override
  void onWindowClose() {
    if (tray && (m.prefs['CloseToTray'] ?? true)) {
      windowManager.hide();
    } else {
      exit();
    }
  }

  @override
  void onWindowMinimize() {
    if (tray && m.prefs['MinimizeToTray'] == true) windowManager.hide();
  }

  void exit() async {
    if (exiting) return;
    exiting = true;
    m.removeListener(menu);
    await m.close();
    if (!mobile) {
      if (tray) await trayManager.destroy();
      await windowManager.destroy();
    }
  }
}
