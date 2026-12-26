# HTunnel Flutter 预览版

在「配置」里点击加号，选择 .htunnel 文件或粘贴配置链接。勾选服务并连接后，复制对应的本地映射地址。断开后可修改端口，留空恢复源端口。请勿向他人公开链接或设备文件。

「已选服务」显示勾选数和服务总数。「本地映射」统计当前配置实际绑定的本地端口，包括按需连接的服务。服务行显示所在隧道的往返延迟，多条隧道有测量值时，仪表盘显示最低到最高值。

在「配置」页点击对应配置右侧的垃圾桶，核对配置名称后确认删除。本机的配置、端口设置和设备密钥会删除，原始导入文件和服务端权限组会保留。再次使用需要有效的配置文件或链接。若提示正在使用，请先断开该配置，包括 HMCL 和游戏占用的连接。

## Windows

删除共享配置时，HMCL 在此配置下保存的游戏实例选择记录（`instance.txt`）也会被清除。游戏实例和存档不受影响。

解压整个目录，运行 htunnel.exe。请先从托盘退出旧版。本版使用公开版 SSH 扩展名，需要配套的 0.3.0 服务端。请勿直接连接早期预览版服务器。客户端使用当前用户目录下的 .htunnel，请先备份已有配置。请保留 htunnel-ui.exe、htunneld.exe 和 data 目录。本预览包未签名。与 HMCL 同时使用时请确保内置的 htunneld.exe 完全相同。切换后台版本前请先结束游戏并退出旧版。

Flutter 通过子进程的标准输入输出发送控制消息。Windows 控制进程连接当前用户的命名管道，检查后台进程的 SID、文件名和文件摘要。凭据由原有 Go 后台通过 DPAPI 保护。TCP 和 UDP 数据都不经过 Dart。

## Linux、Android 和 Apple 平台

- Linux x64 桌面版解包后执行 ./htunnel。需要 GTK 3、libsecret、可用的桌面密钥环和 Ayatana AppIndicator。无托盘环境建议在设置中关闭后台驻留。
- Android 选择对应 ABI 的 APK，普通新手机优先 arm64-v8a。使用预览签名，仅限测试。开始转发时会请求前台服务，切换到其他应用后仍需验证设备厂商的后台限制。
- 这些平台使用独立的设备身份。首次导入使用系统安全存储保存随机生成的本机口令，Go 核心以该口令保护设备密钥。请保留系统密钥库及应用数据。Linux 和 macOS 启动同目录的控制进程，移动端用 FFI 调用本机 Go 库。这些平台不共享 Windows HMCL 的会话。
- macOS 和 iOS 尚需在 Mac 上构建和验证。iOS 仅设计了前台工作模式，尚未实现后台网络扩展。此项目提供本地 TCP/UDP 端口映射，不接管设备路由。

## 从源码构建

使用 Flutter 3.50.4、Go 1.27.5。Windows x64 需 Visual Studio C++ 工具链、CMake 和 Python。仓库根目录运行 `pwsh -File scripts/build_flutter.ps1`，加 `-Android` 可同时构建三个 ABI。Android 需 SDK 36 和 NDK 28.2.13676358。Windows 打包会独立构建后台。需要与启动器联包时参阅 [HMCL 构建说明](../docs/HMCL.md)。

在 flutter_client 下执行 `bash build_unix.sh linux`、`bash build_unix.sh macos` 或 `bash build_unix.sh ios`。Linux 构建需要 clang、ninja、cmake、pkg-config、GTK 3、libsecret、libayatana-appindicator3 的开发包。Apple 平台需要 Xcode 和相应 SDK，脚本面向本机测试，分发需要配置签名。

Windows 桥接和回环测试见[测试说明](../tests/README.md)。
