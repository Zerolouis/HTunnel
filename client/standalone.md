# HTunnel R1 · Go 单服务 TCP 客户端

> 多服务与后台进程请看 [R3 使用说明](README.md)。下面保留 R1 命令供回退。两个版本的配置参数不同。

本版用于验证与现有 V1 服务端的兼容性。Windows x64 的 `htunnel.exe` 可独立运行，无需 Java 或 .NET。仅支持一个已授权的 `game` 类 TCP 服务，可同时转发多条连接。语音、下载专线、自动重连和图形界面仍使用原 Alpha。

## 使用

在解压目录打开 PowerShell。首次使用在可信渠道取得 V1 邀请，执行下列第一条命令，按提示输入邀请和至少 10 个字符的口令。旧设备已有 Java 配置时直接使用后两条，将 `home` 换成已有配置名。测试前先断开旧客户端，避免端口争用。

```powershell
.\htunnel.exe import "$HOME/.htunnel/profiles/home"
.\htunnel.exe list "$HOME/.htunnel/profiles/home"
.\htunnel.exe start "$HOME/.htunnel/profiles/home" mc-main
```

- 口令和邀请通过隐藏输入读取，勿写入参数。配置目录应位于本人私有的本机 NTFS 目录。首次登记使用硬链接发布完整文件，不覆盖已有配置。登记中断时在原目录用相同口令与仍有效的原邀请重试。
- `list` 校验服务清单与心跳，可能包含 R1 尚不支持的服务。`start` 的最后一个参数可以省略，此时选择邀请指定的默认服务，未指定时取首个符合条件的 TCP 服务。
- 将 `BOUND` 行的实际 `127.0.0.1:端口` 填入应用。`READY` 只代表监听就绪。保持终端运行，Ctrl+C 停止。掉线、授权撤回或目标配置变化后本版停止服务。网络恢复后重新执行 start，身份问题先与服主核实。
- 客户端无修改服务端配置的权限。回退时先退出 Go CLI，再用原 Java 客户端和同一配置。不要删除 `device.key` 或将其发给别人。

## 开发与复测

R0 的 `htunneld.exe` 是 Windows 命名管道测试程序，只接受 hello 和 status.get。它不持有设备密钥，也不承载本版的 SSH 流量。R3 再把会话管理迁移进去。

在原 SSHTunnel 工作区根目录运行以下命令。依赖 Go 1.27.5、JDK 17 或更高、.NET 10 SDK、Python 3.11+，以及原 Alpha 的 dist/lib、dist/v1 运行文件。构建脚本优先使用已有 Go 和 JNA 缓存，缺少 JNA 时按固定版本下载并核对摘要。

```powershell
.\tests\legacy\build_r1.ps1
python tests/legacy/r0.py
python tests/r1.py
python tests/r1.py --idle
```

构建脚本已包含 R0 和 R1 快速回归，后面的命令可单独复跑。加 `--idle` 另测 53 秒空闲保活和服务下架。所有设备、邀请与测试服务只在临时目录创建。只编译 CLI 时，在 client 目录运行 `go build -trimpath -o htunnel.exe ./cmd/htunnel`。
