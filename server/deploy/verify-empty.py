"""Only for a newly installed, empty R5 server. The controller closes stdin to restore."""

import os
import select
import socket
import subprocess
import sys
import tempfile
import threading
import time
from pathlib import Path

import yaml


def invoke(*args):
    return subprocess.run(
        ["./tunnelsrv", *args], capture_output=True, check=True, timeout=8
    )


def echo(s):
    with s:
        s.settimeout(15)
        while data := s.recv(65536):
            s.sendall(data)


def listen(sock, udp):
    while True:
        if udp:
            data, addr = sock.recvfrom(16384)
            sock.sendto(data, addr)
        else:
            s, _ = sock.accept()
            threading.Thread(target=echo, args=(s,), daemon=True).start()


def replace(data):
    with tempfile.NamedTemporaryFile(dir=".", delete=False) as f:
        f.write(data)
    os.replace(f.name, "config.yaml")


def verify():
    cfg = Path("config.yaml")
    old = cfg.read_bytes()
    doc = yaml.safe_load(old)
    if doc["groups"] != [] or doc["services"] != []:
        raise SystemExit("Test requires an empty server")
    host, port = doc["listen"].split(":")
    listeners = []
    for ident, lane in [("mc-main", "game"), ("voice", "voice"), ("pack", "bulk")]:
        udp = lane == "voice"
        sock = socket.socket(
            socket.AF_INET, socket.SOCK_DGRAM if udp else socket.SOCK_STREAM
        )
        sock.bind(("127.0.0.1", 0))
        if not udp:
            sock.listen(4)
        listeners.append(sock)
        threading.Thread(target=listen, args=(sock, udp), daemon=True).start()
        doc["services"].append(
            {
                "id": ident,
                "name": ident,
                "kind": "generic",
                "protocol": "udp" if udp else "tcp",
                "target": f"127.0.0.1:{sock.getsockname()[1]}",
                "default_local_port": 25565,
                "lane": lane,
                "port_policy": "dynamic",
            }
        )
    data = yaml.safe_dump(doc, sort_keys=False).encode()
    replace(data)
    try:
        invoke("group-create", "--name", "probe", "--apps", "mc-main,voice,pack")
        data = cfg.read_bytes()
        time.sleep(1.5)
        exported = invoke(
            "group-export",
            "--format",
            "v1",
            "--name",
            "probe",
            "--host",
            host,
            "--port",
            port,
        )
        sys.stdout.buffer.write(exported.stdout)
        sys.stdout.flush()
        select.select([sys.stdin], [], [], 90)
    finally:
        if cfg.read_bytes() == data:
            replace(old)
        if cfg.read_bytes() != old:
            raise RuntimeError("Configuration changed externally")
        time.sleep(1.5)
        print("RESTORED", flush=True)


if __name__ == "__main__":
    verify()
