#!/bin/sh
# First-time install only. Run as the service owner from the unpacked kit.
set -eu
umask 077
test "$(id -u)" -ne 0
test "$#" = 2 || { echo "Usage: sh install-user.sh LAN_IP TCP_PORT" >&2; exit 2; }
root="$HOME/.local/share/htunnel-r5"
units="$HOME/.config/systemd/user"
unit=htunnel-r5.service
test ! -e "$root"
test ! -e "$units/$unit"
test "$(systemctl --user show "$unit" -p LoadState --value)" = not-found
python3 - "$1" "$2" <<'PY'
import ipaddress, socket, sys
addr = ipaddress.IPv4Address(sys.argv[1])
port = int(sys.argv[2])
if not addr.is_private or addr.is_unspecified or not 1024 <= port <= 65535:
    raise SystemExit("Use an assigned private address and unprivileged port")
with socket.socket() as listener:
    listener.bind((str(addr), port))
PY
sha256sum -c SHA256SUMS
mkdir -p "$HOME/.local/share" "$units"
mkdir -m 700 "$root"
install -m 700 tunnelsrv-linux-amd64 "$root/tunnelsrv"
(
  cd "$root"
  ./tunnelsrv init
  sed -i -e "s/127.0.0.1:22222/$1:$2/" -e '/^groups:/,$d' config.yaml
  printf 'groups: []\nservices: []\n' >>config.yaml
  ./tunnelsrv devices
)
install -m 600 "$unit" "$units/$unit"
systemctl --user daemon-reload
systemctl --user enable --now "$unit"
sleep 1
systemctl --user is-active "$unit"
test -n "$(ss -Hltn "sport = :$2")"
