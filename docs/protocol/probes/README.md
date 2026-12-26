# 本机 IPC v1 · R0 固定样例

[共享用例](cases.tsv) 只涉及控制面，不传游戏数据、口令或邀请。每行依次为用例名、期望的 JSON-RPC 错误码（0 表示成功，close 表示异常长度或截断）与请求。三个客户端由 tests/legacy/r0.py 启动，共用一台 Go 探针。独立的 Go CLI 直接调用核心，R3 才接入会话管理。

- Windows 使用当前用户 SID 区分的 Named Pipe，字节模式，仅限本机。服务端通过管道 ACL 和客户端进程令牌核对用户。三个测试客户端从启动器获知可信进程 PID 与路径，匹配系统查询结果后再通信。随机 daemonId 在进程重启后改变。
- 每帧 4 字节无符号大端长度加 1 至 262144 字节 UTF-8 JSON。读写超时 10 秒。单连接顺序处理，最多 16 个并发测试连接。长度违规立即关闭。发送端主动截断时，服务端结束当前读取。Go 单测独立覆盖截断错误。
- 首帧为 hello，参数 version 为数字 1，返回 version、daemonId、capabilities。之后 status.get 返回 daemonId、state=probe、空 endpoints。请求带字符串或数字 id，成功响应原样回传。探针仅接受带 ID 的单个请求，不接受批处理或通知。错误后关闭当前连接，版本不符不会发起业务操作。
- 各实现覆盖单字节分片、拼接两帧、中文 ID、错误版本、缺少握手、错误参数、无效请求、未知方法、错误长度和截断。额外验证错误目标 PID 和双进程争用管道。尚未用第二个系统账号实测拒绝访问。

| 错误码 | error.data.reason |
|---:|---|
| -32700 | PARSE_ERROR |
| -32600 | INVALID_REQUEST |
| -32601 | METHOD_NOT_FOUND |
| -32602 | INVALID_PARAMS |
| -32001 | VERSION_MISMATCH |
| -32002 | HELLO_REQUIRED |
