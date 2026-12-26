import 'dart:convert';
import 'dart:io';

import 'package:file_selector/file_selector.dart';
import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';
import 'package:path/path.dart' as p;
import 'package:window_manager/window_manager.dart';

import 'charts.dart';
import 'control.dart';
import 'model.dart';
import 'motion.dart';

class Screen extends StatefulWidget {
  final Model m;
  final VoidCallback exit;
  const Screen(this.m, this.exit, {super.key});
  @override
  State<Screen> createState() => _ScreenState();
}

class _ScreenState extends State<Screen> {
  Model get m => widget.m;
  static const names = ['仪表盘', '服务映射', '配置', '设置'];
  static const icons = [
    Icons.grid_view_rounded,
    Icons.hub_outlined,
    Icons.folder_open_rounded,
    Icons.settings_outlined,
  ];
  static const _navItemHeight = 48.0;
  static const _navItemGap = 6.0;

  bool pinned = false;

  Future<void> import() async {
    final result = await showSpringDialog<(String, String)>(
      context: context,
      builder: (_) => const ImportDialog(),
    );
    if (result != null) await m.run(() => m.register(result.$1, result.$2));
  }

  Future<String?> prompt(
    String title,
    String hint, {
    bool password = false,
    String text = '',
  }) async {
    var input = text;
    return showSpringDialog<String>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text(title),
        content: TextFormField(
          initialValue: text,
          autofocus: true,
          obscureText: password,
          enableSuggestions: false,
          autocorrect: false,
          decoration: InputDecoration(hintText: hint),
          keyboardType: password ? TextInputType.text : TextInputType.number,
          inputFormatters: password
              ? null
              : [
                  FilteringTextInputFormatter.digitsOnly,
                  LengthLimitingTextInputFormatter(5),
                ],
          onChanged: (v) => input = v,
          onFieldSubmitted: (v) => Navigator.pop(ctx, v),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, input),
            child: const Text('确认'),
          ),
        ],
      ),
    );
  }

  Future<void> connect({bool refresh = false}) async {
    if (m.selected == null) {
      await import();
      return;
    }
    String? pass;
    if (m.legacy.contains(m.selected)) {
      pass = await prompt('迁移旧配置', '原本地口令', password: true);
      if (pass == null) return;
    }
    await m.run(() async {
      if (pass != null) {
        await m.io.call('profile.migrate', {
          'profileId': m.selected,
          'passphrase': pass,
        });
        await m.list();
      }
      if (refresh) {
        await m.load();
      } else {
        await m.toggle();
      }
    });
  }

  Future<void> editPort(Json service) async {
    final id = service['id'];
    final value = await prompt(
      '本地端口',
      '留空使用 ${m.source(service)}',
      text: m.ports[id]?.toString() ?? '',
    );
    if (value == null) return;
    if (value.isEmpty) {
      m.edit(() => m.ports.remove(id));
      return;
    }
    final port = int.tryParse(value);
    if (port == null || port < 1 || port > 65535) {
      m.message('请输入 1–65535 的端口号');
      return;
    }
    m.edit(() => m.ports[id] = port);
  }

  Future<void> stopAll() async {
    final yes = await showSpringDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('停止全部连接？'),
        content: const Text('这会中断所有转发，包括正在使用同一后台的游戏和 HMCL。'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('停止全部'),
          ),
        ],
      ),
    );
    if (yes == true) {
      await m.run(() async {
        await m.io.call('session.stopAll', {'confirm': true});
        await m.refresh();
      });
    }
  }

  Widget chrome() => SizedBox(
    height: 34,
    child: Row(
      children: [
        Expanded(
          child: DragToMoveArea(child: Container(color: Colors.transparent)),
        ),
        _ChromeButton(
          tooltip: '置顶',
          onPressed: () {
            setState(() => pinned = !pinned);
            windowManager.setAlwaysOnTop(pinned);
          },
          child: AnimatedRotation(
            turns: pinned ? -0.12 : 0,
            duration: motionDuration(context, const Duration(milliseconds: 220)),
            curve: Curves.easeOutBack,
            child: Icon(
              pinned ? Icons.push_pin : Icons.push_pin_outlined,
              size: 15,
              color: pinned ? blue : const Color(0xffd0d5df),
            ),
          ),
        ),
        _ChromeButton(
          tooltip: '最小化',
          onPressed: windowManager.minimize,
          child: const Icon(Icons.remove, size: 17, color: Color(0xffd0d5df)),
        ),
        _ChromeButton(
          tooltip: '最大化或还原',
          onPressed: () async {
            if (await windowManager.isMaximized()) {
              windowManager.unmaximize();
            } else {
              windowManager.maximize();
            }
          },
          child: const Icon(
            Icons.crop_square,
            size: 15,
            color: Color(0xffd0d5df),
          ),
        ),
        _ChromeButton(
          tooltip: '关闭',
          hoverColor: const Color(0xffca3044),
          onPressed: windowManager.close,
          child: const Icon(Icons.close, size: 17, color: Color(0xffd0d5df)),
        ),
      ],
    ),
  );

  Widget sidebar(double width) => AnimatedContainer(
    duration: motionDuration(context, kSidebarExpandDuration),
    curve: Curves.easeInOutCubic,
    width: width >= 1360 ? 212 : 178,
    decoration: const BoxDecoration(
      color: Color(0xff1b1d20),
      border: Border(right: BorderSide(color: line)),
    ),
    padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 20),
    child: Column(
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(9, 0, 0, 29),
          child: Row(
            children: [
              Image.asset('assets/htunnel.png', width: 34),
              gap,
              Flexible(
                child: FittedBox(
                  fit: BoxFit.scaleDown,
                  child: label('HTunnel', size: 19, weight: FontWeight.w700),
                ),
              ),
            ],
          ),
        ),
        Stack(
          children: [
            Column(
              children: [
                for (int i = 0; i < 4; i++)
                  Padding(
                    padding: const EdgeInsets.only(bottom: _navItemGap),
                    child: SizedBox(
                      height: _navItemHeight,
                      child: HoverSurface(
                        radius: 15,
                        padding: const EdgeInsets.symmetric(horizontal: 14),
                        color: i == m.page
                            ? const Color(0xff2c3645)
                            : Colors.transparent,
                        onTap: () => m.navigate(i),
                        child: Row(
                          children: [
                            TweenAnimationBuilder<Color?>(
                              tween: ColorTween(
                                end: i == m.page
                                    ? const Color(0xff79aeff)
                                    : muted,
                              ),
                              duration: motionDuration(
                                context,
                                kSurfaceMotionDuration,
                              ),
                              builder: (_, color, _) =>
                                  Icon(icons[i], size: 20, color: color),
                            ),
                            gap,
                            Expanded(
                              child: TweenAnimationBuilder<Color?>(
                                tween: ColorTween(
                                  end: i == m.page
                                      ? const Color(0xff9cc5ff)
                                      : const Color(0xffe1e5ee),
                                ),
                                duration: motionDuration(
                                  context,
                                  kSurfaceMotionDuration,
                                ),
                                builder: (_, color, _) => label(
                                  names[i],
                                  size: 14,
                                  color: color,
                                  weight: i == m.page
                                      ? FontWeight.w600
                                      : FontWeight.w500,
                                ),
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
              ],
            ),
            StretchingSelectionIndicator(
              color: const Color(0xff79aeff),
              index: m.page,
              stride: _navItemHeight + _navItemGap,
              itemHeight: _navItemHeight,
              start: 2,
              indicatorWidth: 3.5,
              indicatorHeight: 20,
            ),
          ],
        ),
        const Spacer(),
        Row(
          children: [
            gap,
            AnimatedContainer(
              duration: motionDuration(context, kSurfaceMotionDuration),
              width: 8,
              height: 8,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                color: m.online ? green : muted,
                boxShadow: m.online
                    ? [
                        BoxShadow(
                          color: green.withValues(alpha: 0.45),
                          blurRadius: 6,
                        ),
                      ]
                    : null,
              ),
            ),
            gap,
            Expanded(
              child: TweenAnimationBuilder<Color?>(
                tween: ColorTween(end: m.online ? green : muted),
                duration: motionDuration(context, kSurfaceMotionDuration),
                builder: (_, color, _) =>
                    label(m.online ? '后台运行中' : '后台离线', color: color),
              ),
            ),
          ],
        ),
      ],
    ),
  );

  Widget bottom() => FloatingPillDock(
    items: [
      for (int i = 0; i < 4; i++)
        DockItem(icon: icons[i], label: i == 1 ? '映射' : names[i]),
    ],
    selectedIndex: m.page,
    onSelected: m.navigate,
    surfaceColor: panel,
    lensColor: const Color(0xff3a4659),
    activeColor: const Color(0xff9cc5ff),
    inactiveColor: muted,
    borderColor: const Color(0xff3b3e46),
  );

  Widget header() => Padding(
    padding: const EdgeInsets.fromLTRB(2, 10, 0, 16),
    child: Row(
      children: [
        Expanded(
          child: AnimatedSwitcher(
            duration: motionDuration(context, kSurfaceMotionDuration),
            switchInCurve: Curves.easeOutCubic,
            switchOutCurve: Curves.easeInCubic,
            layoutBuilder: (current, previous) => Stack(
              alignment: AlignmentDirectional.centerStart,
              children: [...previous, ?current],
            ),
            transitionBuilder: (child, anim) => FadeTransition(
              opacity: anim,
              child: SlideTransition(
                position: anim.drive(
                  Tween(begin: const Offset(0, 0.14), end: Offset.zero),
                ),
                child: child,
              ),
            ),
            child: Align(
              key: ValueKey(m.title),
              alignment: AlignmentDirectional.centerStart,
              child: label(m.title, size: 25, weight: FontWeight.bold),
            ),
          ),
        ),
        AnimatedSwitcher(
          duration: motionDuration(context, const Duration(milliseconds: 220)),
          transitionBuilder: (child, anim) => FadeTransition(
            opacity: anim,
            child: ScaleTransition(
              scale: anim.drive(Tween(begin: 0.82, end: 1.0)),
              child: child,
            ),
          ),
          child: m.busy
              ? const Padding(
                  key: ValueKey('busy'),
                  padding: EdgeInsets.all(8),
                  child: SizedBox.square(
                    dimension: 22,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  ),
                )
              : Tooltip(
                  key: ValueKey(m.online),
                  message: m.online ? '转发核心运行中' : '后台离线',
                  child: AnimatedContainer(
                    duration: motionDuration(context, kSurfaceMotionDuration),
                    width: 40,
                    height: 40,
                    decoration: BoxDecoration(
                      shape: BoxShape.circle,
                      color: m.online ? green : line,
                    ),
                    child: Icon(
                      m.online ? Icons.check_rounded : Icons.cloud_off_outlined,
                      size: 21,
                      color: m.online ? const Color(0xff123021) : muted,
                    ),
                  ),
                ),
        ),
        if (m.page < 2 && m.selected != null && !m.mine) ...[
          gap,
          ElasticPress(
            enabled: !m.busy,
            maxGrowth: 5,
            child: IconButton.filledTonal(
              tooltip: '刷新服务',
              onPressed: m.busy ? null : () => connect(refresh: true),
              icon: const Icon(Icons.refresh_rounded),
            ),
          ),
        ],
        if (m.page == 0 || m.page == 2) ...[
          gap,
          ElasticPress(
            enabled: !m.busy,
            maxGrowth: 5,
            child: IconButton.filledTonal(
              tooltip: '导入配置',
              onPressed: m.busy ? null : import,
              icon: const Icon(Icons.add_rounded),
            ),
          ),
        ],
        if (m.page == 1 && m.selected != null) ...[
          gap,
          ElasticPress(
            enabled: !m.busy,
            maxGrowth: 6,
            child: FilledButton(
              onPressed: m.busy ? null : connect,
              child: AnimatedSwitcher(
                duration: motionDuration(
                  context,
                  const Duration(milliseconds: 160),
                ),
                child: Text(m.mine ? '断开' : '连接', key: ValueKey(m.mine)),
              ),
            ),
          ),
        ],
      ],
    ),
  );

  Widget stat(String name, String value) => Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    mainAxisSize: MainAxisSize.min,
    children: [
      label(name, color: muted, size: 12),
      const SizedBox(height: 4),
      label(value, size: 15, weight: FontWeight.w600, tabular: true),
    ],
  );

  Widget hero() => Container(
    decoration: BoxDecoration(
      borderRadius: BorderRadius.circular(29),
      color: panel,
    ),
    child: Stack(
      clipBehavior: Clip.none,
      children: [
        Positioned.fill(
          child: ClipRRect(
            borderRadius: BorderRadius.circular(29),
            child: GlowBackdrop(
              running: m.mine,
              centerFromEnd: 75,
              buttonSize: Power.baseSize,
            ),
          ),
        ),
        Padding(
          padding: const EdgeInsets.all(18),
          child: Row(
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    FittedBox(
                      fit: BoxFit.scaleDown,
                      child: Row(
                        children: [
                          const Icon(Icons.monitor_heart_outlined, size: 18),
                          const SizedBox(width: 7),
                          label('状态', weight: FontWeight.w600),
                          gap,
                          AnimatedContainer(
                            duration: motionDuration(
                              context,
                              kSurfaceMotionDuration,
                            ),
                            curve: Curves.fastOutSlowIn,
                            decoration: BoxDecoration(
                              color: m.shared ? const Color(0xff214334) : line,
                              borderRadius: BorderRadius.circular(20),
                            ),
                            padding: const EdgeInsets.symmetric(
                              horizontal: 10,
                              vertical: 5,
                            ),
                            child: AnimatedSwitcher(
                              duration: motionDuration(
                                context,
                                const Duration(milliseconds: 160),
                              ),
                              child: label(
                                '●  ${m.state}',
                                key: ValueKey(m.state),
                                size: 11,
                                color: m.shared ? green : muted,
                                weight: FontWeight.w600,
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                    const Spacer(),
                    HoverSurface(
                      color: Colors.transparent,
                      radius: 16,
                      padding: const EdgeInsets.symmetric(
                        horizontal: 6,
                        vertical: 5,
                      ),
                      elastic: true,
                      elasticGrowth: 5,
                      onTap: () =>
                          m.selected == null ? import() : m.navigate(2),
                      child: Row(
                        children: [
                          const CircleAvatar(
                            backgroundColor: Color(0xff34496a),
                            radius: 21,
                            child: Icon(
                              Icons.language,
                              color: Color(0xff9bc5ff),
                            ),
                          ),
                          gap,
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                label(
                                  m.selected ?? '添加配置',
                                  size: 20,
                                  weight: FontWeight.bold,
                                ),
                                const SizedBox(height: 3),
                                label(
                                  m.selected == null
                                      ? '导入文件或粘贴链接'
                                      : m.shared
                                      ? '${m.mappedCount} 个映射  ·  127.0.0.1'
                                      : '${m.services.length} 项服务  ·  127.0.0.1',
                                  color: muted,
                                  size: 12,
                                ),
                              ],
                            ),
                          ),
                        ],
                      ),
                    ),
                    const Spacer(),
                    FittedBox(
                      child: Row(
                        children: [
                          stat('连接时长', m.elapsed),
                          const SizedBox(width: 22),
                          stat('隧道延迟', m.latency),
                          const SizedBox(width: 22),
                          stat(
                            '活动连接',
                            '${(m.tunnel['tcpFlows'] ?? 0) + (m.tunnel['udpFlows'] ?? 0)}',
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
              ),
              const SizedBox(width: 6),
              Power(
                m.selected == null
                    ? '导入'
                    : m.mine
                    ? '断开'
                    : '连接',
                m.mine,
                m.busy ? null : connect,
              ),
            ],
          ),
        ),
      ],
    ),
  );

  Widget tile(IconData icon, String title, String value, int page) => Expanded(
    child: box(
      Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(icon, size: 16, color: muted),
              const SizedBox(width: 7),
              label(title, color: muted),
            ],
          ),
          const SizedBox(height: 7),
          label(value, size: 16, weight: FontWeight.w600, tabular: true),
        ],
      ),
      radius: 20,
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 13),
      tap: () => m.navigate(page),
      elastic: true,
      elasticGrowth: 5,
      hoverLift: true,
    ),
  );

  Widget home(double w) {
    final charts = Row(
      children: [
        Expanded(child: Chart(m.up, upload: true)),
        gap,
        Expanded(child: Chart(m.down, upload: false)),
      ],
    );
    return Column(
      children: [
        if (w >= 830) ...[
          SizedBox(
            height: 210,
            child: Row(
              children: [
                Expanded(child: hero()),
                gap,
                Expanded(child: charts),
              ],
            ),
          ),
          gap,
          Row(
            children: [
              tile(Icons.dns_outlined, '本地监听', '127.0.0.1', 1),
              gap,
              tile(Icons.folder_open_rounded, '当前配置', m.selected ?? '选择配置', 2),
              gap,
              tile(
                Icons.checklist_rounded,
                '已选服务',
                '${m.selectedCount} / ${m.services.length}',
                1,
              ),
              gap,
              tile(Icons.hub_outlined, '本地映射', '${m.mappedCount} 个', 1),
            ],
          ),
        ] else ...[
          SizedBox(height: 202, child: hero()),
          gap,
          SizedBox(height: 174, child: charts),
        ],
        gap,
        mappings(w),
      ],
    );
  }

  Widget mapping(Json s, bool compact) {
    final String id = s['id'], protocol = s['protocol'].toUpperCase();
    final ep = m.endpoint(id);
    final bound = (ep?['port'] ?? 0) > 0;
    final editable = !m.mine && !bound;
    final port = bound ? ep!['port'] : m.ports[id] ?? m.source(s);
    final address = '${ep?['host'] ?? '127.0.0.1'}:$port';
    final text = m.mappingState(s, ep);
    final ready = ep?['state'] == 'ready';
    final name = Row(
      children: [
        Checkbox(
          value: !m.disabled.contains(id),
          onChanged: !m.mine && !m.busy
              ? (v) => m.edit(() {
                  if (v == true) {
                    m.disabled.remove(id);
                  } else {
                    m.disabled.add(id);
                  }
                })
              : null,
        ),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              label(s['name'], size: 15, weight: FontWeight.w600),
              const SizedBox(height: 3),
              TweenAnimationBuilder<Color?>(
                tween: ColorTween(end: ready ? green : muted),
                duration: motionDuration(context, kSurfaceMotionDuration),
                builder: (_, color, _) => label(text, color: color, size: 12),
              ),
            ],
          ),
        ),
      ],
    );
    final detail = Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        box(
          label(
            protocol,
            size: 11,
            color: protocol == 'TCP' ? const Color(0xff95c4ff) : green,
            weight: FontWeight.w700,
          ),
          color: protocol == 'TCP'
              ? const Color(0xff293f5e)
              : const Color(0xff23463d),
          radius: 8,
          padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 5),
        ),
        gap,
        label('${m.source(s)}   →', color: muted, tabular: true),
        gap,
        box(
          Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              label('$port', size: 14, tabular: true),
              if (editable) ...[
                const SizedBox(width: 6),
                const Icon(Icons.edit_outlined, size: 14, color: muted),
              ],
            ],
          ),
          color: const Color(0xff31343a),
          tap: editable ? () => editPort(s) : null,
          elastic: editable,
          elasticGrowth: 4,
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
        ),
        SizedBox(
          width: 60,
          child: AnimatedSwitcher(
            duration: motionDuration(context, const Duration(milliseconds: 180)),
            child: bound
                ? TextButton(
                    key: const ValueKey('copy'),
                    onPressed: () async {
                      await Clipboard.setData(ClipboardData(text: address));
                      if (mounted) {
                        ScaffoldMessenger.of(context).showSnackBar(
                          SnackBar(
                            content: Text('已复制 $address'),
                            duration: const Duration(seconds: 2),
                          ),
                        );
                      }
                    },
                    child: const Text('复制'),
                  )
                : editable
                ? TextButton(
                    key: const ValueKey('reset'),
                    onPressed: m.ports.containsKey(id)
                        ? () => m.edit(() => m.ports.remove(id))
                        : null,
                    child: const Text('重置'),
                  )
                : const SizedBox.shrink(key: ValueKey('empty')),
          ),
        ),
      ],
    );
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 11),
      child: compact
          ? Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                name,
                const SizedBox(height: 6),
                FittedBox(child: detail),
              ],
            )
          : Row(
              children: [
                Expanded(child: name),
                detail,
              ],
            ),
    );
  }

  Widget mappings(double w) => box(
    Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            const Icon(Icons.hub_outlined, size: 18),
            gap,
            label('服务映射', size: 16, weight: FontWeight.bold),
            const Spacer(),
            if (m.page == 0 && m.selected != null)
              TextButton(
                onPressed: () => m.navigate(1),
                child: const Text('管理映射  ›'),
              ),
          ],
        ),
        const SizedBox(height: 5),
        Text(
          m.selected == null
              ? '从服主分享的配置文件或链接开始。'
              : m.mine
              ? '复制本地地址即可使用，断开后可以修改端口。'
              : '源端口 → 本地端口，点击端口修改，留空恢复默认。',
          style: const TextStyle(color: muted, fontSize: 12),
        ),
        gap,
        if (m.selected == null)
          ElasticPress(
            maxGrowth: 6,
            child: FilledButton.icon(
              onPressed: import,
              icon: const Icon(Icons.add),
              label: const Text('导入配置'),
            ),
          )
        else if (m.services.isEmpty)
          ElasticPress(
            maxGrowth: 6,
            child: OutlinedButton(
              onPressed: () => connect(refresh: true),
              child: const Text('获取服务列表'),
            ),
          ),
        for (final s in m.services) ...[
          const Divider(height: 1, color: line),
          mapping(s, w < 560),
        ],
      ],
    ),
  );

  Future<void> confirmDelete(String id) async {
    if (m.inUse(id)) {
      m.message(
        m.owner == id ? '请先在仪表盘断开「$id」，再删除配置。' : '「$id」正在被其他应用使用，请先结束相关连接。',
      );
      return;
    }
    final confirmed = await showSpringDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        scrollable: true,
        title: const Text('删除本机配置？'),
        content: Text(
          '将删除「$id」及其端口设置和本机设备密钥。\n\n'
          '原始文件、服务端权限组和其他设备不受影响。再次使用需要有效的配置文件或链接重新导入。',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('取消'),
          ),
          FilledButton(
            style: FilledButton.styleFrom(
              backgroundColor: const Color(0xffb33942),
              foregroundColor: Colors.white,
            ),
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('确认删除'),
          ),
        ],
      ),
    );
    if (confirmed != true || !mounted) return;
    await m.run(() => m.deleteProfile(id));
    if (mounted && !m.profiles.contains(id) && m.notice == null) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text('已删除本机配置「$id」'),
          duration: const Duration(seconds: 2),
        ),
      );
    }
  }

  Widget profiles() => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      AnimatedEntryList<String>(
        items: m.profiles,
        keyOf: (id) => id,
        itemBuilder: (context, id, leaving) => Padding(
          padding: const EdgeInsets.only(bottom: 12),
          child: box(
            Row(
              children: [
                const Icon(Icons.language, color: Color(0xff97bfff)),
                gap,
                Expanded(child: label(id, size: 16, weight: FontWeight.w600)),
                gap,
                label(
                  id == m.owner
                      ? '已连接'
                      : m.inUse(id)
                      ? '共享中'
                      : m.legacy.contains(id)
                      ? '待迁移'
                      : id == m.selected
                      ? '当前配置'
                      : '选择',
                  color: m.inUse(id) ? green : muted,
                ),
                const Icon(Icons.chevron_right, size: 18),
                IconButton(
                  tooltip: '删除配置「$id」',
                  onPressed: leaving || m.busy || !m.online
                      ? null
                      : () => confirmDelete(id),
                  icon: Icon(
                    Icons.delete_outline_rounded,
                    size: 21,
                    color: m.inUse(id) ? muted : const Color(0xffffa5ac),
                  ),
                ),
              ],
            ),
            color: id == m.selected ? const Color(0xff263b58) : panel,
            padding: const EdgeInsets.fromLTRB(16, 8, 6, 8),
            tap: leaving ? null : () => m.run(() async => m.select(id)),
            elastic: !leaving,
            elasticGrowth: 5,
          ),
        ),
      ),
      ElasticPress(
        maxGrowth: 6,
        child: FilledButton.icon(
          onPressed: import,
          icon: const Icon(Icons.add),
          label: const Text('导入配置'),
        ),
      ),
    ],
  );

  Widget option(String key, String title, bool fallback) => SwitchListTile(
    title: Text(title),
    value: m.prefs[key] ?? fallback,
    onChanged: (v) => m.setPref(key, v),
  );

  Widget settings() => Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      label('启动与关闭', size: 16, weight: FontWeight.w600),
      gap,
      box(
        Column(
          children: [
            if (!mobile) ...[
              option('CloseToTray', '关闭窗口时在后台运行', true),
              option('MinimizeToTray', '最小化时隐藏到托盘', false),
            ],
            option('AutoConnect', '启动时自动连接上次使用的配置', false),
          ],
        ),
        padding: const EdgeInsets.symmetric(vertical: 8),
      ),
      if (mobile)
        Padding(
          padding: const EdgeInsets.all(14),
          child: Text(
            Platform.isIOS
                ? 'iOS 预览版仅支持前台转发，切换到其他应用后系统可能会暂停连接。'
                : '连接后会启动前台服务，切换到游戏时请保留 HTunnel。',
          ),
        ),
      gap,
      box(
        Column(
          children: [
            ListTile(
              leading: const Icon(
                Icons.stop_circle_outlined,
                color: Color(0xffff9393),
              ),
              title: const Text('停止全部连接'),
              onTap: (m.snapshot['leases'] as List?)?.isNotEmpty == true
                  ? stopAll
                  : null,
            ),
            if (!mobile)
              ListTile(
                leading: const Icon(Icons.logout_rounded),
                title: const Text('退出 HTunnel'),
                onTap: widget.exit,
              ),
          ],
        ),
        padding: const EdgeInsets.symmetric(vertical: 8),
      ),
      gap,
      label('HTunnel  ·  Flutter 预览版 0.3.0', color: muted),
    ],
  );

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: m,
    builder: (context, _) {
      final screen = MediaQuery.sizeOf(context).width, side = screen >= 800;
      return Scaffold(
        body: SafeArea(
          child: Column(
            children: [
              if (!mobile && !Platform.isMacOS) chrome(),
              Expanded(
                child: Row(
                  children: [
                    AnimatedNavVisibility.sidebar(
                      visible: side,
                      child: sidebar(screen),
                    ),
                    Expanded(
                      child: Padding(
                        padding: EdgeInsets.symmetric(
                          horizontal: screen < 500 ? 12 : 20,
                        ),
                        child: Column(
                          children: [
                            header(),
                            AnimatedNoticeBar(
                              message: m.notice,
                              onDismiss: () => m.message(null),
                            ),
                            Expanded(
                              child: Align(
                                alignment: Alignment.topCenter,
                                child: ConstrainedBox(
                                  constraints: BoxConstraints(
                                    maxWidth: m.page >= 2 ? 780 : 1780,
                                  ),
                                  child: LayoutBuilder(
                                    builder: (context, c) =>
                                        FadeThroughSwitcher(
                                          child: SingleChildScrollView(
                                            key: ValueKey(m.page),
                                            padding: const EdgeInsets.only(
                                              bottom: 16,
                                            ),
                                            child: switch (m.page) {
                                              0 => home(c.maxWidth),
                                              1 => mappings(c.maxWidth),
                                              2 => profiles(),
                                              _ => settings(),
                                            },
                                          ),
                                        ),
                                  ),
                                ),
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ],
                ),
              ),
              AnimatedNavVisibility.bottomNavigation(
                visible: !side,
                child: bottom(),
              ),
            ],
          ),
        ),
      );
    },
  );
}

class _ChromeButton extends StatefulWidget {
  const _ChromeButton({
    required this.tooltip,
    required this.onPressed,
    required this.child,
    this.hoverColor,
  });

  final String tooltip;
  final VoidCallback onPressed;
  final Widget child;
  final Color? hoverColor;

  @override
  State<_ChromeButton> createState() => _ChromeButtonState();
}

class _ChromeButtonState extends State<_ChromeButton> {
  bool _hovered = false;

  @override
  Widget build(BuildContext context) {
    final hover = widget.hoverColor ?? Colors.white.withValues(alpha: 0.08);
    return Tooltip(
      message: widget.tooltip,
      child: MouseRegion(
        cursor: SystemMouseCursors.click,
        onEnter: (_) => setState(() => _hovered = true),
        onExit: (_) => setState(() => _hovered = false),
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTap: widget.onPressed,
          child: AnimatedContainer(
            duration: motionDuration(context, kHoverFadeDuration),
            width: 44,
            height: 34,
            color: _hovered ? hover : Colors.transparent,
            alignment: Alignment.center,
            child: widget.child,
          ),
        ),
      ),
    );
  }
}

class ImportDialog extends StatefulWidget {
  const ImportDialog({super.key});
  @override
  State<ImportDialog> createState() => _ImportState();
}

class _ImportState extends State<ImportDialog> {
  final url = TextEditingController(), name = TextEditingController();
  String? error;
  @override
  void dispose() {
    url.dispose();
    name.dispose();
    super.dispose();
  }

  Future<void> choose() async {
    try {
      final f = await openFile();
      if (f == null) return;
      if (await f.length() > 2054) throw const FormatException();
      final value = utf8.decode(await f.readAsBytes()).trim();
      if (!mounted) return;
      if (!value.startsWith('htunnel://')) throw const FormatException();
      url.text = value;
      if (name.text.isEmpty) name.text = p.basenameWithoutExtension(f.name);
      setState(() => error = null);
    } catch (_) {
      if (mounted) setState(() => error = '请选择有效的 .htunnel 或 .txt 配置文件');
    }
  }

  @override
  Widget build(BuildContext context) => AlertDialog(
    scrollable: true,
    title: const Text('导入配置'),
    content: SizedBox(
      width: 430,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          OutlinedButton.icon(
            onPressed: choose,
            icon: const Icon(Icons.file_open_outlined),
            label: const Text('选择配置文件'),
          ),
          gap,
          TextField(
            controller: url,
            decoration: const InputDecoration(
              labelText: '配置链接',
              hintText: 'htunnel://…',
            ),
            autocorrect: false,
            enableSuggestions: false,
            obscureText: true,
          ),
          gap,
          TextField(
            controller: name,
            maxLength: 40,
            decoration: const InputDecoration(labelText: '配置名称'),
          ),
          if (error != null)
            Text(error!, style: const TextStyle(color: Color(0xffff9393))),
        ],
      ),
    ),
    actions: [
      TextButton(
        onPressed: () => Navigator.pop(context),
        child: const Text('取消'),
      ),
      FilledButton(
        onPressed: () {
          if (name.text.trim().isEmpty ||
              !url.text.trim().startsWith('htunnel://')) {
            setState(() => error = '请填写配置名称和有效的配置链接');
            return;
          }
          Navigator.pop(context, (name.text.trim(), url.text.trim()));
        },
        child: const Text('导入配置'),
      ),
    ],
  );
}
