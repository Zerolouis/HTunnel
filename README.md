# HTunnel

HTunnel 让用户通过本地 TCP 和 UDP 端口访问获授权的服务。管理员在服务端选择应用、配置权限组并分发文件或链接。客户端导入一次即可连接。

## 使用前

公开预览版 0.3.0 使用固定的 SSH 扩展后缀 @htunnel.example，和实际服务器地址无关。请配套使用本版本的服务端和客户端。早期预览版使用了不同的扩展名，无法直接混用。

1. 按照[服务端说明](server/README.md)启动服务，创建应用和权限组。
2. 在管理台导出配置，私下交给获授权的用户。配置链接可以登记设备，Base64 编码不提供保密性。
3. 在客户端导入配置，勾选要连接的服务，连接后使用界面显示的本地地址。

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
