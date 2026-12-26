# HTunnel 管理控制台

控制台使用 Vue 3 和 Vuetify 3，静态文件随 Go 服务端发布。管理端和玩家 SSH 入口独立。管理端默认关闭，启用后只能绑定 IPv4 回环地址。无需在路由器上增加映射，也无需在运行服务端的机器上安装 Node.js。

## 访问已启用的实例

在管理电脑上使用已验证主机密钥的 SSH 账号。Windows 用户可以从仓库根目录运行以下脚本，按实际账号和地址替换 `user@server`。它需要已可用的 SSH 密钥登录，重复执行会复用相同的转发。

```powershell
powershell.exe -NoProfile -File server/deploy/open-admin.ps1 -SshTarget user@server
```

也可以用 OpenSSH 手动转发，保留命令行窗口。

```sh
ssh -NT -o ExitOnForwardFailure=yes -L 127.0.0.1:18765:127.0.0.1:18765 user@server
```

打开 [本机控制台](http://127.0.0.1:18765/)，粘贴服务端工作目录下 `admin.token` 的内容。此密钥有全部管理权限，勿与玩家配置文件一起分发。页面将登录状态保存在当前标签页的 `sessionStorage` 中，右上角选择“退出登录”可清除。脚本会输出转发进程 PID，需要关闭后台转发时可在 Windows 中结束对应 SSH 进程。

## 查看转发连接

进入[转发连接](http://127.0.0.1:18765/#connections)，或点击服务表格中的活跃流数量查看指定服务。页面每 2 秒更新一次，可以暂停查看、搜索用户或设备、筛选服务及协议。顶部汇总始终统计全部正在转发的连接。已建立 SSH 会话的客户端可能还没有访问任何后端，此时转发连接为零。

路径从服务端看到的 SSH 对端开始，经过实际接入地址，最后到达后端。展开可查看设备 ID、配置的公网入口、服务端出站地址、时间及流量。上行指从客户端发往后端，下行方向相反，均不含 SSH 和 UDP 传输帧头。TCP 建连时间仅指服务端到目标的连接耗时。UDP 按转发通道统计，丢弃数仅含服务端下行队列溢出、过期和超长包，不能据此判断全程丢包率。

“最近结束”保留最近 50 条转发记录，包含源地址和设备信息，仅在服务进程内存中保存，重启即清空。仅已通过管理认证的请求能读取这些记录。无转发内容、配置密钥或玩家凭据。

### 客户端 IP 归属地

转发路径中的客户端节点显示城市和运营商，例如“杭州电信”。展开可查看更完整的地区信息，搜索框支持城市、省份和运营商。结果来自 SSH 对端的出口 IP，只能近似判断网络归属。经过代理、转发或 NAT 后，看到的可能是中转节点。局域网、回环和运营商共享地址单独标注，不推测城市。地址库不提供的字段会省略。

启用管理台时，服务端会从工作目录加载可选的 [ip2region IPv4 数据库](https://github.com/lionsoul2014/ip2region/tree/9550007bea1b32b0ac95a8c56bd763d67fc4e39d/data)。查询只读本机内存，不向第三方发送玩家 IP。数据库缺失或加载失败不影响转发。以下命令在 Ubuntu 安装已验证的快照，更新时应同时更换版本和校验值。重启会断开当前会话并清空最近记录。

```sh
set -eu
cd ~/.local/share/htunnel-r5
umask 077
file=$(mktemp ./region.XXXXXX)
curl -fsSL https://raw.githubusercontent.com/lionsoul2014/ip2region/9550007bea1b32b0ac95a8c56bd763d67fc4e39d/data/ip2region_v4.xdb -o "$file"
echo "6521281ff8f6a9c03559cf8b140fc7d7e884e1d56fb439cc3e32dc533c8aea4e  $file" | sha256sum -c -
mv "$file" ip2region_v4.xdb
systemctl --user restart htunnel-r5
```

## 日常操作

1. 在「应用」里添加 TCP 或 UDP 后端。使用私有或回环 IPv4 地址。应用 ID 留空时按协议和端口自动生成，同协议同端口的多个后端请分别填写唯一 ID。新应用默认不加入任何权限组。
2. 打开[权限组](http://127.0.0.1:18765/#groups)，点「新建权限组」。填写组名，勾选一个或多个应用，保存。例如创建「周末联机」并勾选 Minecraft 和 TeamSpeak。
3. 在组所在行点「导出配置文件」或「复制导入链接」。朋友可以直接将链接粘贴到桌面端或 HMCL 的「配置链接」栏。文件与复制的链接使用同一凭据，默认是 Base64URL 编码，仅便于传递，任何人都能解码。旧客户端可在「兼容旧客户端」勾选后复制或下载 V1。两种格式的有效期相同，均不得公开。客户端首次导入会生成独立设备密钥并上报系统和架构。旧邀请和旧设备已失效，请用新配置名重新导入。
4. 点击设备计数查看组内设备。编辑权限组后，已移除的应用立即断开，新增的应用可在刷新或重连后使用。删除应用前先从相关组取消勾选。停用的组可以清空应用。
5. 「停用」会断开组内全部会话并拒绝新登记和重连。「启用」会恢复未过期的当前链接及未撤销设备的权限。撤销单台设备仅使其当前密钥失效，持有文件者仍可用新密钥登记。文件泄露请立即重置链接，并检查和撤销不认识的设备。
6. 新建权限组时可以选永久、24 小时或自定义分钟、小时、天。原有权限组默认永久。在列表中点击「链接有效期」下的值可修改当前链接期限。保存时开始计时，列表按浏览器本地时间显示截止日期。重复下载、复制、停用再启用均不续期。
7. 点击「重置链接」并确认，原有链接和文件立即失效。之后按需重新导出。过期链接只能重置，不能通过修改有效期重新启用。过期或重置不影响已登记设备或现有连接。

- **系统设置**可调整下载通道总限速、每台设备的新会话上限。游戏和语音分别占用 SSH 会话。监听地址、密钥路径和其余固定限制仍在服务端文件中维护。
- **运行总览**每 4 秒读取一次状态，流量统计的是转发的数据载荷，排除 SSH 封装。每 2 秒采样，保留最近 1 小时。设备最近连接变动、累计流量和最近 250 条活动日志均从本次启动开始计。日志只记录管理台操作与运行事件，不作为长期审计记录。

保存前会核对配置版本，冲突时关闭编辑框、刷新后重新编辑。保存将重写 `config.yaml`，原有 YAML 注释和排版不会保留。上一个版本保存在 `config.yaml.bak`。如需回退，先检查备份，再在服务端工作目录执行以下命令，策略会自动重载。

```sh
install -m 600 config.yaml.bak config.yaml.restore && mv config.yaml.restore config.yaml
```

权限组的应用范围和启用状态在 YAML 中，回退可能重新启用已停用的组。可重复导出的组密钥与设备记录存放在 `state.db`，请按密钥文件保护该库及备份。重置、期限与撤销记录也在数据库中。还原旧数据库或降级到旧版服务端可能恢复已作废的链接。

## 构建和首次启用

从项目根目录执行，使用 Node.js 22.12 或更新的兼容版本、npm、Go 1.27.5。Linux CI 也执行前端构建。跳过前端构建且没有已有静态资源时，Go 仍可构建 CLI 和隧道，但启用管理端会报错。

```sh
(cd server/admin && npm ci && npm run build)
go -C server test ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C server build -trimpath -o ../tunnelsrv-linux-amd64 .
```

确保已有 R5 实例已换用内嵌前端的程序。首次启用时以服务所属用户执行以下命令。将 `tunnel.example.com:22222` 换成玩家真正使用的域名和端口，导出时会检查 IPv4 解析结果。保持 `admin.token` 为独立的随机密钥，勿放在 URL、源码或系统服务参数中。

```sh
cd ~/.local/share/htunnel-r5
umask 077
python3 -c 'import secrets; open("admin.token","x").write(secrets.token_urlsafe(32)+"\n")'
mkdir -p ~/.config/systemd/user/htunnel-r5.service.d
cat > ~/.config/systemd/user/htunnel-r5.service.d/web.conf <<'EOF'
[Service]
Environment=HTUNNEL_ADMIN=127.0.0.1:18765
Environment=HTUNNEL_PUBLIC_ADDR=tunnel.example.com:22222
EOF
systemctl --user daemon-reload
systemctl --user restart htunnel-r5
systemctl --user is-active htunnel-r5
ss -ltn 'sport = :18765'
```

重启会断开现有会话，请选择无人在线时操作。轮换管理密钥时用同样的随机生成方式写入临时文件，保持权限 `0600`，替换 `admin.token` 后重启服务并更新管理电脑上的私有副本。要关闭控制台，移走 `web.conf`，重新加载 systemd 用户配置并重启服务。
