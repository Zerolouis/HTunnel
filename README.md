# HTunnel

HTunnel 是为应对中国电信家宽公网访问限速而开发的 TCP / UDP 转发服务。如果你在家里开了 Minecraft 服务器或语音服务，外网朋友能直连，但传输速度受限，可以试试通过 HTunnel 连接。

玩家把游戏或语音软件连到自己电脑上的本地端口。HTunnel 客户端通过加密的 SSH 隧道将流量送到服主的 HTunnel 服务端，再由服务端转发给获授权的应用。游戏和语音可以共用一个公网 TCP 入口。

```mermaid
flowchart LR
    A[游戏或语音软件] -->|本地端口| B[HTunnel 客户端]
    B -->|公网 SSH 隧道| C[HTunnel 服务端]
    C -->|TCP| D[游戏服]
    C -->|UDP| E[语音服]
```

服主需要有玩家能连到的公网入口。HTunnel 改变了应用流量的传输方式，无法提高宽带套餐的上行带宽。实际效果取决于线路和限速方式，建议在同一时段对比直连和转发的表现。

## 快速开始

从 [GitHub Releases 下载 v0.3.0](https://github.com/Zerolouis/HTunnel/releases/tag/v0.3.0)。玩家选择 Windows x64 的 Desktop 包，服主按系统选择 Linux 或 Windows x64 的 Server 包。请使用配套版本，早期预览版与 v0.3.0 无法直接混用。

### 玩家连接

1. 完整解压 Desktop 包，运行 `htunnel.exe`。
2. 在「配置」里点击加号，选择服主发来的 `.htunnel` 文件或粘贴配置链接。只需导入一次。
3. 勾选要用的服务，点击连接，复制对应服务的本地映射地址。
4. 以 Minecraft Java 版为例，在「多人游戏」里选择「直接连接」，填入客户端显示的地址，例如 `127.0.0.1:25565`。游戏期间保持 HTunnel 连接。

如果本地端口已占用，先断开连接，修改端口后重新连接。游戏里也要改用新的本地地址。更多操作见[桌面客户端说明](flutter_client/README.md)。

### 服主部署

以下以 Linux x64 为例，假设 Minecraft Java 版和 HTunnel 服务端在同一台机器上，游戏服已监听 `127.0.0.1:25565`。Windows 用户可参考[服务端说明](server/README.md)。

**1. 初始化服务端。** 将 Server 包解压到独立目录，在该目录中执行一次以下命令。

```sh
chmod +x ./tunnelsrv-linux-amd64
./tunnelsrv-linux-amd64 init
```

**2. 配置转发。** 编辑生成的 `config.yaml`，再设置路由器和防火墙。请将示例中的 `192.168.1.100` 换成 HTunnel 服务端所在机器的局域网 IPv4 地址。

| 位置 | 示例 | 用途 |
| --- | --- | --- |
| `listen` | `192.168.1.100:22222` | 默认只监听本机。改为监听局域网地址，以接收路由器转发的连接 |
| `services` 中 `mc-main` 的 `target` | `127.0.0.1:25565` | HTunnel 服务端访问游戏服的地址。游戏服在另一台机器上时，改用它的局域网地址 |
| 路由器端口映射 | 公网 TCP `22222` → `192.168.1.100:22222` | 将公网端口映射到 `listen`，并在防火墙放行该入口 |

只开游戏服时可删除[示例配置](server/example.yaml)中的 `voice` 条目。使用 HTunnel 时，无需将游戏、语音或管理台端口映射到公网。

**3. 创建权限组并导出配置。** 将下面的 `play.example.org` 换成指向公网 IP 的域名或公网 IP 本身，`--port` 填路由器映射的外部端口。在服务端目录执行以下命令。

```sh
umask 077
./tunnelsrv-linux-amd64 group-create --name friends --apps mc-main
./tunnelsrv-linux-amd64 group-export --name friends --host play.example.org --port 22222 > friends.htunnel
./tunnelsrv-linux-amd64 serve
```

保持服务端运行，将 `friends.htunnel` 私发给玩家。上面的权限组只允许访问游戏服。如果还配置了语音服务，创建组时可用 `--apps mc-main,voice` 同时授权。也可以[启用管理台](server/deploy/ADMIN.md)来管理权限组、导出配置和查看实时连接。

> **配置文件和链接都是访问凭据。** 有效期内可以重复使用并登记多台设备，Base64 编码不提供保密性。请勿公开分享。需要收回整组访问权限时，可在管理台停用该组。

## 组件

| 组件 | 代码和使用说明 | 职责 |
| --- | --- | --- |
| 服务端 | [server](server/README.md) · [管理台](server/deploy/ADMIN.md) | Go 转发服务、Vue 管理台、权限组和部署脚本 |
| Flutter 客户端 | [flutter_client](flutter_client/README.md) | 桌面和移动界面、配置管理、服务映射、流量与托盘 |
| CLI 和共享核心 | [client](client/README.md) · [命令入口](client/cmd) | Go 核心、Windows 后台、命令行、桌面桥接进程和移动库 |
| HMCL | [独立仓库接入](docs/HMCL.md) | 上游启动器 fork，通过 IPC 复用同一版本的 Windows 后台 |

服务端与客户端使用独立的 Go 模块。Flutter、CLI 和 HMCL 的 Windows 版本共同使用 `htunneld.exe`，协议变更与集成测试在主仓库一起维护。HMCL 只在启动器构建和联测时需要检出。

## 开发入口

以下命令均从仓库根目录运行。每项可独立构建，联包需要先完成 Flutter 和 HMCL 构建。

| 目标 | 命令 | 输出目录 |
| --- | --- | --- |
| Windows 服务端含管理台 | `pwsh -File scripts/build_server.ps1` | `dist/server/` |
| Windows Flutter | `pwsh -File scripts/build_flutter.ps1` | `release/flutter/` |
| Windows CLI | `pwsh -File scripts/build_cli.ps1` 后运行 `python scripts/package_cli.py` | `release/cli/` |
| HMCL 单文件启动器 | `pwsh -File scripts/build_hmcl.ps1` | `release/hmcl/` |
| Windows 玩家联测包 | `python scripts/package_windows.py` | `release/windows/` |

Linux 服务端构建见 [服务端说明](server/README.md)。Android、Linux 和 Apple 平台见 [Flutter 构建说明](flutter_client/README.md)。构建过程使用 `dist/`，可分发文件放在 `release/`。本地配置、密钥和真实测试账户都不进入仓库。

## 协议与验证

- [本地 IPC](docs/protocol/IPC_V1.md) · [构建和回归测试](tests/README.md)
- [转发性能](docs/PERFORMANCE.md) · [桌面测试](flutter_client/PERFORMANCE.md)
- [隐私与贡献检查](SECURITY.md)
