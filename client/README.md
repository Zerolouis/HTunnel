# HTunnel CLI 和 Go 客户端核心

`cmd/htunnelctl` 是 Windows CLI，`cmd/htunneld` 是后台。Flutter 使用 `cmd/htunnel-ui` 桥接桌面进程，移动端使用 `cmd/htunnel-mobile`。这些入口共享 `internal/core`。早期单服务命令 `cmd/htunnel` 见[兼容性测试说明](standalone.md)。

解压到本人可控的目录，保留同一目录中的 `htunnel.exe` 和 `htunneld.exe`。前者负责命令行，后者按需启动并持有 SSH 连接。无需安装系统服务、Java 或 .NET。每个 Windows 用户同时运行一个后台实例、解锁一个配置。兼容现有 V1 服务端。

## 第一次使用

在解压目录打开 PowerShell。已有 Alpha 或 R1 配置的用户跳过导入，先退出旧客户端。CLI 以配置名选择 `%USERPROFILE%\.htunnel\profiles\<名称>`，不接受路径。名称限 1 到 40 个汉字、英文字母、数字、下划线或短横线，避开 Windows 保留名。

```powershell
.\htunnel.exe import home
.\htunnel.exe list
.\htunnel.exe list home
.\htunnel.exe start home mc-main voice
```

1. 只有首次登记需要 `import`。按隐藏提示粘贴权限组配置链接，设备密钥由当前 Windows 账户的 DPAPI 保护。中断重试沿用同名配置和仍有效的邀请。已有口令配置请先在Flutter 中迁移，未迁移时命令行仍会提示原口令。
2. `list` 列出已保存的配置。`list home` 按需解锁并显示授权清单，未申请服务时约 30 秒后重新锁定。
3. 把 `mc-main voice` 换成清单里的服务 ID。只用游戏时可以指定 `mc-main`。不传服务 ID 时使用邀请中的默认服务，若未指定则选择首个 game 类 TCP 服务。CLI 列出的服务都必须可用。
4. 看到 `READY` 后，按 `ENDPOINTS` 中的实际端口连接。例如游戏使用 `127.0.0.1:50123`。以最近一次状态为准。`standby` 表示下载线路等待首次访问。后台不探测游戏登录或语音协商，`backendHealth` 为 `unknown`。本机其他程序也可以访问回环端口，请保留应用自身的身份验证。
5. 这个 PowerShell 窗口保持运行。按 Ctrl+C 只释放本次申请。多个窗口申请同一服务时共享端口。最后一次释放会关闭 SSH 并重新锁定。所有控制端断开后，空闲后台约 10 秒退出。

## 查看与接管

在另一个 PowerShell 中查看一次状态，或持续观察变化。

```powershell
.\htunnel.exe status
.\htunnel.exe watch
```

可以将一组服务交给已经启动的同用户进程。将下面的示例 PID 换成实际游戏进程号。看到 `ATTACHED` 后命令行自动退出，游戏退出后释放该次申请。跟踪的是指定进程，不会自动改为跟踪它的子进程。

```powershell
.\htunnel.exe attach home 12345 mc-main voice
```

先用 `status` 查看所有受影响的使用者。只有确定要中断当前用户全部连接时才执行 `.\htunnel.exe stop-all --confirm`。

## 排查与回退

- `PORT_IN_USE` 表示本地端口被占用。新配置默认采用源端口，旧服务端回退到下发的默认本地端口，可在桌面端修改。`PROFILE_BUSY` 时先查看正在使用的配置，勿直接停止他人的游戏。
- 网络中断时保留未变更的本地映射，重新解析主机名并退避重连。旧 TCP 流会结束，需要游戏自行重连。离线 UDP 不会重放。`HOST_KEY_MISMATCH` 或 `AUTH_DENIED` 会停止重试，请向服主核实指纹或设备权限。
- 遇到 `untrusted pipe process image` 时，请从正在运行的后台程序所在目录使用配套 CLI，或正常退出原版本后等待空闲回收。不要混用多个目录下的两个 EXE。
- 回退时先结束 R3 的全部使用请求和观察窗口，再从原版客户端打开相同配置。

## 开发者复测

从源码根目录运行 `.\scripts\build_cli.ps1`。使用 Go 1.27.5，脚本优先使用项目本地的 Go 工具链。运行 `.\scripts\build_cli.ps1 -Integration` 还需要 Python 3.11 或更高版本及 `dist\server\tunnelsrv.exe`（运行 `pwsh -File scripts/build_server.ps1` 构建）。测试前请先正常退出该用户的生产实例。测试只使用临时身份和回环端口。
