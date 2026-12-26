# HMCL 联动

HMCL 自身由独立的 fork 维护。把含有 `HMCLTunnel/build.gradle.kts` 的仓库检出到主仓库根目录下的 `HMCL/`。主仓库忽略此目录，单独构建服务端、CLI 或 Flutter 时不需要检出。本仓库不包含该扩展或启动器二进制。

在 Windows 安装 JDK 25、Go 和 Python 3.11+，于主仓库根目录执行以下命令。首次构建还需 Gradle 下载依赖。

```powershell
pwsh -File scripts/build_hmcl.ps1
```

脚本把当前 Go 后台、摘要和许可证注入启动器，验证内置文件，输出 `release/hmcl/HMCL-HTunnel.exe` 和相应源码包。缓存完整后可加 `-Offline`。解压源码包后也能从其根目录构建。

启动器需要 64 位 Java 17 或更高版本。进入「多人联机」下的「隧道联机」，选择已导入的配置或导入权限组文件，连接后选择游戏实例。启动器通过 [IPC](protocol/IPC_V1.md) 将活跃连接交给游戏进程。

若需和 Flutter 一起分发，先构建 Windows Flutter，再执行 `python scripts/package_windows.py`。联包时校验两个应用的后台逐字节一致。更换不兼容的后台前先退出游戏和托盘应用。
