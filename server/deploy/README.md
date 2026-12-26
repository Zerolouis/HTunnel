# R5 联测服务

[玩家联测步骤](玩家联测.md)

## 已部署实例的维护

日常管理权限组、导出配置、调整服务和查看连接可使用 [Web 管理控制台](ADMIN.md)。

在 Ubuntu 上用部署时的普通用户执行。入口使用既有 TCP 映射。Minecraft 和 TeamSpeak 的目标地址只保存在服务器的 `config.yaml` 中。对外不增加 UDP 映射。

```sh
cd ~/.local/share/htunnel-r5
systemctl --user status htunnel-r5.service
./tunnelsrv devices
```

在管理台创建权限组、勾选应用并导出配置文件。也可以在服务目录创建并导出同时涵盖两个应用的新组。

```sh
umask 077
set -C
./tunnelsrv group-create --name friends --apps mc-main,ts-voice
python3 "$KIT/export-group.py" --name friends --host "$PUBLIC_HOST" --port 22222 > friends.htunnel
```

文件在有效期内可供多台设备登记。私发给可信的朋友，文件泄露请重置链接并检查已登记设备。撤销单个设备用 `./tunnelsrv revoke "$DEVICE_ID"`。测试结束时如要停用整个入口，执行以下命令。保留配置、密钥和数据库可以在之后恢复。

```sh
systemctl --user disable --now htunnel-r5.service
ss -Hltn 'sport = :22222'
```

恢复时先确认映射目标和端口无冲突，执行 `systemctl --user enable --now htunnel-r5.service`。需要备份时先停服，再把 `config.yaml`、`host_ed25519.key`、`state.db` 作为一组限制访问。请勿把空策略备份直接覆盖到运行目录，撤下服务会中断现有连接。

## 在新机器复现部署

以下步骤只适用于全新实例。当前实例无需重复执行。目标为 Linux amd64、systemd 用户服务、Python 3 和 PyYAML。检查 `loginctl show-user "$(id -u)" -p Linger`，无人登录时继续运行需要用户服务管理器常驻。

1. 从仓库根目录构建无 CGO 的 Linux 二进制。将生成的文件和 `server/deploy` 中的安装脚本、用户服务单元、配置脚本放入临时安装目录。使用本地生成的 SHA-256 清单核对传输结果。清单应包括 `tunnelsrv-linux-amd64`、`htunnel-r5.service` 和 `install-user.sh`。
2. 在目标机安装目录执行 `sh install-user.sh "$LAN_IP" "$TCP_PORT"`。脚本拒绝覆盖已有实例。初始策略为空，不开放默认示例应用和权限组。
3. 可选的空实例联测使用 Windows 的 `python tests/r5_service.py --host "$LanHost" --user "$LanUser"`。它会在空实例上临时配置回环后端，执行一次服务重启并撤销设备。在已有玩家策略的实例上不能使用此脚本。
4. 从服务工作目录执行 `python3 "$KIT/setup-apps.py" --minecraft "$MC_ENDPOINT" --teamspeak "$TS_ENDPOINT"`。后端使用内网 IPv4 和端口。脚本先用服务端自身校验暂存配置，再原子替换空策略。监听设置与密钥保持原样。
5. 分别用 `tests/r5_mc_status.py` 和 `tests/r5_ts_status.py` 验证后端与本地转发端口。前者只进行服务器列表查询，后者只做 TeamSpeak 初始握手。游戏登录和真实通话由测试者完成。

```sh
npm --prefix server/admin ci
npm --prefix server/admin run build
mkdir -p dist/server
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C server build -trimpath -buildvcs=false -o ../dist/server/tunnelsrv-linux-amd64 .
```

## 联测材料

分别构建 [Flutter](../../flutter_client/README.md) 和 [HMCL](../../docs/HMCL.md)，再执行 `python scripts/package_windows.py`。联测包包含 Flutter ZIP、HMCL 启动器及其对应源码、玩家说明。各组配置文件必须与可分享的包分开保管。
