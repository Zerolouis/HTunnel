# HTunnel 服务端

服务端使用 Go。管理控制台位于 [admin](admin)，由 Vite 构建到 `webdist/build` 并嵌入服务端。运行时无需 Node.js。

## 构建

在仓库根目录运行 `pwsh -File scripts/build_server.ps1` 构建 Windows 版。Linux x64 上使用以下命令。依赖 Go 1.27.5、Node.js 22.12+ 和 npm。

```sh
npm --prefix server/admin ci
npm --prefix server/admin run build
go -C server test ./...
mkdir -p dist/server
CGO_ENABLED=0 go -C server build -trimpath -o ../dist/server/tunnelsrv-linux-amd64 .
```

[管理台配置与访问](deploy/ADMIN.md) · [部署与维护](deploy/README.md) · [示例配置](example.yaml)

## 初始化和授权

把构建出的可执行文件放入独立的服务目录。使用当前用户独占的目录，以普通用户运行。首次启动在同一目录执行以下命令。

```sh
chmod +x ./tunnelsrv-linux-amd64
./tunnelsrv-linux-amd64 init
```

Windows x64 用 `.\tunnelsrv.exe init`。后续命令也将可执行文件名替换为 `.\tunnelsrv.exe`。初始化生成 config.yaml 与主机密钥，首次使用状态存储时创建 state.db。不要覆盖旧密钥或数据库。备份时停服，并将三个文件一起保管。

1. 编辑 config.yaml。默认只监听 127.0.0.1:22222，适合同机验证。跨机时填入实际承接端口转发的本机 IPv4 和内部 TCP 端口。只需要一个 TCP 入口。示例域名和端口要换成玩家可访问的公网入口。避免与现有服务或测速任务争用端口。
2. 把 services 下的 target 改为自己管理的实际服务地址，只接受回环或私网 IPv4 加端口。默认是本机 TCP 25565 和 UDP 24454。没有语音服务时移除 voice 条目。客户端与后端同机时避免占用相同 UDP 端口。新应用需要在权限组中明确授权。
3. 启动 `./tunnelsrv-linux-amd64 serve`。在[管理台](deploy/ADMIN.md)创建权限组并直接导出文件，或在同一目录另开终端执行下列命令。没有语音应用时将 `--apps` 改为 `mc-main`。

```sh
umask 077
./tunnelsrv-linux-amd64 group-create --name friends --apps mc-main,voice
./tunnelsrv-linux-amd64 group-export --name friends --host play.example.org --port 22222 > friends.htunnel
./tunnelsrv-linux-amd64 devices
```

在管理台可设置有效期或重置链接。有效期内文件可重复导入，请仅私发给可信的朋友。用 `revoke <设备ID>` 吊销单台设备。停用权限组可阻止整组连接和新登记。
