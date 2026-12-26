# HTunnel IPC v1 · Windows

供 Flutter、Windows CLI 和 HMCL 适配器使用。参考实现见 `client/internal/ipc` 和 `tests/r3.py`。协议独立于 SSH V1。`htunneld.exe serve` 仅运行 R0 探针，永远不要向探针提交邀请或口令。

## 连接

按当前用户 SID 连接 `\\.\pipe\HTunnel-v1-<SID>`。首次连接未找到可用实例时，按可信绝对路径启动 `htunneld.exe run --auto`，短暂等待并重试。首个管道实例独占创建。服务端只授予本用户 SID 访问权，拒绝远程连接，核验客户端进程 SID。客户端须先核对管道服务端进程的 SID 和程序路径，随后才握手和交付凭据。Windows CLI 仅信任同目录的后台程序。

Flutter 通过同目录的 `htunnel-ui.exe` 寻找随包后台，HMCL 从启动器中释放内置后台。跨目录连接前检查实际进程名及文件内容，Go 桥接进程比较 SHA-256，Java 逐字节比较。同用户程序仍需受信，内容核对不代替发行签名。快照新增可选的 `tunnel.preferred`，用于选择邀请指定的服务。Flutter 定期查询快照，Java 适配器约每 700 毫秒查询一次，进服前另行同步复核。

每帧为 4 字节大端无符号长度和相应字节数的 UTF-8 JSON，最大 262144 字节，不含长度头。零长、超长或截断会断开。每个请求带字符串或数字 `id`，不支持批量调用。第一帧限 5 秒，单次服务端写限 3 秒，同时最多 32 条管道。命令行请求限时 40 秒。

```json
{"jsonrpc":"2.0","id":1,"method":"hello","params":{"version":1}}
```

响应 `result` 包含 `version`、`daemonId`、`capabilities` 和保密的 `resumeToken`。原管道断开后 5 秒内可重新握手，附上 `params.resumeToken` 恢复原持有者。连接仍活跃、凭证过期或实例已更换时拒绝恢复。新实例需要重新确认状态，不能复用旧 lease。不要把握手原文、凭据或恢复令牌写入日志。

## 请求与响应

| 方法 | params | result |
|---|---|---|
| `profile.list` | `{}` | `profiles` 为配置名数组，`legacy` 为待迁移的旧配置名称 |
| `profile.import` | `profileId, invite, passphrase?` | `profileId`。登记成功后仍需解锁。invite 同时支持 V1 和以 htunnel://v2/ 开头的 Base64URL 链接 |
| `profile.unlock` | `profileId, passphrase?` | 隧道快照。同配置已解锁时直接返回 |
| `profile.migrate` | `profileId, passphrase` | 通过旧口令解密并以当前 Windows 用户 DPAPI 保护同一设备身份，保留旧密钥 |
| `profile.delete` | `profileId, confirm: true` | 仅删除本机该配置、端口设置及设备密钥，返回 `deleted: true`。未确认返回 `CONFIRM_REQUIRED`，加载中或该配置有租约时返回 `PROFILE_BUSY`，目录含其他文件时返回 `PROFILE_EXTRA_FILES`。不撤销服务端授权。 |
| `session.acquire` | `profileId, requestId, required[], optional[]` | `leaseId, endpoints[]` |
| `session.attachProcess` | `leaseId, pid, startedAtMs` | `attached: true`。启动时间为 Unix 毫秒，须与进程创建时间一致 |
| `session.release` | `leaseId` | `released`。不存在时为 false，不能释放其他持有者的记录 |
| `status.get` | `{}` | 完整快照 |
| `events.subscribe` | `{}` | 完整快照，然后接收 `status.changed` 通知。断开即取消订阅 |
| `session.stopAll` | `confirm: true` | `stopped: true`。仅用于用户明确确认的全局操作 |

```json
{"jsonrpc":"2.0","id":2,"method":"session.acquire","params":{"profileId":"home","requestId":"launch-42","required":["mc-main"],"optional":["voice"]}}
```

- Windows 新配置省略 `passphrase`，使用 `device.dpapi`，口令参数仅用于旧客户端兼容。新配置按服务 ID 读取本地 `desktop.json` 中的 `Ports` 覆盖值，未指定时使用 `sourcePort`，旧服务端回退到 `defaultLocalPort`。端口被占用时返回冲突，已共享的监听不会被强制迁移。
- 每次启动生成一个 `requestId`，长度 1–128 字节。该持有者在记录有效期内按相同参数重试可取回相同记录。服务顺序也应保持一致。每次最多申请 64 个不同服务，进程最多保留 64 条记录。
- 必需服务未授权或绑定失败会撤销本次新端口。可选服务失败时逐项报告，不获得该服务引用。至少需要一个成功的映射。相同服务共享监听。两个列表皆空时选择配置中的默认服务或首个 game TCP。
- 交接前由管道持有，意外断开后有 5 秒宽限期。交接后由已核验的同用户进程句柄维持，进程终止或显式释放即回收。每条记录只能交接一次。最后一条记录释放后锁定配置。解锁后一直未使用约 30 秒也会锁定。

## 状态与错误

快照含 `daemonId, sequence, profileId, tunnel, leases`。`leases` 中每项含 `leaseId, services, pid`，未交接时 PID 为 0。`tunnel` 包含 `state, reason, revision, services, endpoints, lanes, tcpFlows, udpFlows, udpDropped, uploadedBytes, downloadedBytes`。部分字段在锁定或无故障时为空或省略。每条线路报告 `state, generation, rttMs`，尚无测量时 RTT 为 -1。

可选字段 uploadedBytes 和 downloadedBytes 分别为当前隧道累计上传和下载的 TCP、UDP 有效载荷字节数，包含所有共享该隧道的客户端，不计 SSH 帧和控制消息。重新创建隧道后计数从零开始，消费方应在切换配置、后台实例变化或计数回退时重置采样基线。

映射按 `id` 标识。关注 `host, port, protocol, lane, portPolicy, references, backendHealth` 及 `state`。只有 `ready` 和按需的 `standby` 可以交付应用。`connecting` 和 `reconnecting` 需等待。`UNAVAILABLE`、`PORT_IN_USE` 不应使用旧端口。撤权后仍持有的逻辑请求可在服务恢复时重新绑定。

每 200 毫秒检查一次变化，通知不带 `id`，`params` 为完整快照。订阅队列最多 8 项，溢出淘汰旧状态。按 `daemonId` 区分实例，序号跳跃或断线重连后用 `status.get` 重新同步。订阅与普通请求共用连接时按 `id` 分派回复，独立处理通知。

业务错误按 `error.data.reason` 处理。协议不兼容为 `-32001 VERSION_MISMATCH`，缺少握手为 `-32002 HELLO_REQUIRED`。`-32011 PROFILE_BUSY` 可先查占用。`-32012` 表示服务或端口不可用。`-32013` 表示持有者、恢复凭证或进程身份问题。`-32014` 包括 `UNLOCK_FAILED`、`HOST_KEY_MISMATCH` 和 `AUTH_DENIED`。V1 无法从 SSH 认证失败可靠地区分设备吊销与其他拒绝。登记被拒绝时返回 `REGISTRATION_REJECTED`，可能是过期、重置或停用。其他业务错误使用 `-32010`，包括 `LOCKED`、`REQUEST_CONFLICT`、`LEASE_LIMIT` 和 `CONFIRM_REQUIRED`。
