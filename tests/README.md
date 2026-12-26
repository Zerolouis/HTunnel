# 构建与测试

构建入口集中在 [scripts](../scripts)，命令见[项目首页](../README.md)。以下命令从根目录执行。测试服务端放在 `dist/server/`，CLI 放在 `dist/cli/`，Flutter 控制进程放在 `dist/flutter/`。

## 日常验证

使用 Go 1.27.5、Python 3.11+、Node.js 和 Flutter，按需将工具加入 PATH。

```powershell
go -C client test ./...
pwsh -File scripts/build_server.ps1
python tests/flutter_ipc.py
python tests/flutter_portable.py
pwsh -File scripts/build_flutter.ps1
```

Flutter 构建包含静态检查及组件测试。单独验证界面可进入 `flutter_client` 执行 `flutter test`。桥接测试使用临时文件和回环服务，Windows IPC 测试使用独立的命名管道。

## Windows CLI

以下完整测试使用当前 Windows 用户的管道。请在没有其他 HTunnel 会话的独立测试账号中运行。

```powershell
pwsh -File scripts/build_cli.ps1 -Integration
python scripts/package_cli.py
python tests/r3_auto.py --package
```

## R5 隔离验收

[正式入口的部署与验证](../server/deploy/README.md) 与常规 CI 分开。请勿在有玩家的服务上重跑空配置测试。测试原始数据输出到 `dist/results/`。

### 三条连接持续传输

使用下文的测试局域网环境。测试单独启动临时服务，持续下载 12 Mbps 的合成数据，保持游戏 TCP 与语音 UDP 回显，后台进程由脚本独占。默认运行 30 分钟，接收约 2.7 GB 数据，不保存传输正文。加 `--quick` 可预检 15 秒。请勿与本机桌面或 HMCL 共用同一个测试账户同时运行。

```powershell
python tests/r5_soak.py --host $LanHost --user $LanUser --quick
python tests/r5_soak.py --host $LanHost --user $LanUser
```

### 启动器进程接管

先构建服务端和 [HMCL](../docs/HMCL.md)，使用 JDK 25、Python 3.11+。需要当前用户没有在运行的 HTunnel 后台，且回环 UDP 24454 可用。首条命令测试启动器界面，第二条测试子进程接管。

```powershell
python tests/hmcl_ui.py
python tests/r5_launch.py
```

使用 `--conflict` 可以追加跨版本拒绝测试。这需要 `dist/cli/htunneld.exe` 为与启动器内置版本不同的旧版后台，可使用已归档 R3 包。测试以临时 Java 程序代替游戏资源，在空目录中调用打包版 HMCL 的 DefaultLauncher。分别核对旧版主机与端口参数、1.20.1 Quick Play 参数、映射有效性和进程接管。等待超过 5 秒回收宽限期后才允许子进程发送回显。不读取玩家账号、模组、存档或服务器列表。

### 测试局域网对照

这部分手动运行，不在常规 CI 内执行。Windows 测试端需要 Python 的 psutil、OpenSSH、Java Alpha CLI 依赖、Flutter 桌面 ZIP 及其构建目录。Ubuntu 测试端与 Windows 使用同一个私网 /24，具备 Python 3、ss、普通用户密钥登录和已核验的 SSH 主机记录。脚本将本地构建的 Linux V1 服务端传入临时目录，退出后检查监听是否释放。请在空闲时段运行，吞吐用例会占用较多局域网带宽。

```powershell
python tests/r5_lan.py --host $LanHost --user $LanUser
python tests/r5_qos.py --host $LanHost --user $LanUser
python tests/r5_report.py $ThroughputJsonl $QosJsonl
```

前两个命令分别生成带时间戳的 JSONL。将同一轮完整输出的两个文件路径传给第三个命令。中途失败须重测该批，不能跨批拼接。每批吞吐包含 Java 与 Go 各五轮，延迟与下载测试使用 12 和 32 Mbps 两档预算，每档包含直连、Java 和 Go。直连的三个临时监听在测试机的私网地址上，仅处理 SSH 来源地址的请求。结果中的 UDP 延迟为往返时间。

### R5 跨网对照

跨网回归是独立的手动测试。需准备隔离的测试端点，使用自己的吞吐、延迟与直连数据离线复算。

```powershell
python tests/r5_wan_report.py $WanThroughputJsonl $WanQosJsonl $WanDirectJsonl
```

测试使用 Linux x64 驱动直接调用 Windows 后台所用的 Go 核心。驱动放在 `client/testdata/r5wan`，不随发布包分发。从仓库根目录构建时使用以下命令。

```powershell
New-Item -ItemType Directory -Force dist/results | Out-Null
Start-Job -WorkingDirectory $PWD -ScriptBlock {
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'linux'
    $env:GOARCH = 'amd64'
    go -C client build -trimpath -o ../dist/results/r5wan ./testdata/r5wan
    if ($LASTEXITCODE) { throw 'Build failed' }
} | Receive-Job -Wait -AutoRemoveJob
```

WSL 端的 `r5_remote.py` 与 `r5_metrics.py` 放在独立临时目录，目录中还包含 `r5wan`、`java21/bin/java` 及 Java Alpha 和依赖 JAR。脚本从标准输入读取一次性邀请，在一对测试内复用同一个临时设备。第一个参数为 0 时测 30 秒单流，12 或 32 时测两路并发下载。第二个参数为轮次，奇数轮先跑 Java，偶数轮先跑 Go。先确认服务端提供该模式对应的测试后端，不能对正式游戏实例运行。

直连测量单独使用 `r5_direct.py` 的 serve 和 measure 模式，两端依次传入地址、端口和预算。通过管理连接将服务端标准输出中的短期随机值传给客户端标准输入。该值只用于筛掉无关流量，会出现在直连测试数据中。仅使用独立测试端口和合成内容。每轮限制为两次 TCP 回显会话、两次下载和最多 840 个 UDP 回显，关闭服务端标准输入即可结束，最长 45 秒。运行前后都要核对端口占用情况。设备地址、密钥、管理连接和传输脚本只留在本地工作区。


## 早期协议对照

`tests/legacy/` 保留早期服务端、Java 命令行和跨语言探针构建脚本。复测 Java 基线时依次运行 `python tests/legacy/deps.py`、`python tests/legacy/package.py` 和 `python tests/legacy/package_v1.py`。另见[单服务客户端](../client/standalone.md)和[IPC 探针说明](../docs/protocol/probes/README.md)。
