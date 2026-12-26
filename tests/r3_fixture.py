"""Home Linux only. Server and loopback services exist until the SSH stdin closes."""

import hashlib
import ipaddress
import json
import os
import select
import socket
import subprocess as sp
import sys
import tempfile
import threading
import time
from pathlib import Path


def service(udp=False, bulk=False, direct=False):
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM if udp else socket.SOCK_STREAM)
    s.bind((address if direct else "127.0.0.1", 0))

    def handle(conn):
        with conn:
            conn.settimeout(18)
            if bulk:
                if soak:
                    start = time.monotonic()
                    # A sequence marker in each 20 ms block detects gaps or replay.
                    for i in range(soak * 50):
                        time.sleep(max(0, start + (i + 1) / 50 - time.monotonic()))
                        conn.sendall(i.to_bytes(8, "big") + b"H" * (budget * 2500 - 8))
                elif direct:
                    # Two senders share the same budget as V1. Sleep against a fixed clock.
                    start = time.monotonic()
                    payload = b"H" * (budget * 625)
                    for i in range(1000):
                        time.sleep(max(0, start + (i + 1) * 0.01 - time.monotonic()))
                        conn.sendall(payload)
                else:
                    for _ in range(budget * 25 // 4):
                        conn.sendall(b"H" * 100000)
            else:
                conn.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
                while data := conn.recv(16384):
                    conn.sendall(data)

    def worker():
        while True:
            if udp:
                msg, src = s.recvfrom(65535)
                if direct and (src[0] != peer or len(msg) != 160):
                    continue
                s.sendto(msg, src)
            else:
                conn, src = s.accept()
                if direct and src[0] != peer:
                    conn.close()
                    continue
                threading.Thread(target=handle, args=(conn,), daemon=True).start()

    if not udp:
        s.listen(5)
    threading.Thread(target=worker, daemon=True).start()
    return s.getsockname()[1]


address = sys.argv[1]
comparison = sys.argv[5:] == ["compare"]
soak = int(sys.argv[6]) if sys.argv[5:6] == ["soak"] else 0
assert soak in (0, 15, 1800)
if comparison:
    peer, _, incoming, _ = os.environ["SSH_CONNECTION"].split()
    assert incoming == address and ipaddress.ip_address(address).is_private
    assert ipaddress.ip_address(peer) in ipaddress.ip_network(
        address + "/24", strict=False
    )
budget = int(sys.argv[2])
assert budget in (12, 32)
size = int(sys.argv[3])
assert 0 < size < 16000000
payload = sys.stdin.buffer.read(size)
assert hashlib.sha256(payload).hexdigest() == sys.argv[4]
with tempfile.TemporaryDirectory(prefix="ht-r3-") as root:
    os.chdir(root)
    Path("srv").write_bytes(payload)
    os.chmod("srv", 0o700)

    def ctl(*a):
        return sp.run(
            ["./srv", *a], capture_output=True, check=True, timeout=8
        ).stdout.strip()

    ctl("init")
    with socket.socket() as s:
        s.bind((address, 0))
        port = s.getsockname()[1]
    cfg = Path("config.yaml")
    y = (
        cfg.read_text()
        .replace("127.0.0.1:22222", f"{address}:{port}")
        .replace(":25565", f":{service()}")
        .replace(":24454", f":{service(udp=True)}")
        .replace("policy: fixed", "policy: dynamic")
        .replace("policy: preferred", "policy: dynamic")
        .replace("bulk_total_mbps: 80", f"bulk_total_mbps: {budget}")
    )
    y += f"""
  - id: pack
    kind: generic
    name: download
    protocol: tcp
    target: "127.0.0.1:{service(bulk=True)}"
    default_local_port: 30033
    lane: bulk
    port_policy: dynamic
"""
    cfg.write_text(y)
    ctl("group-create", "--name", "test", "--apps", "mc-main,voice,pack")
    token = ctl(
        "group-export",
        "--format",
        "v1",
        "--name",
        "test",
        "--host",
        address,
        "--port",
        str(port),
    )
    proc = sp.Popen(["./srv", "serve"], stdout=sp.PIPE)
    try:
        assert proc.stdout.readline().startswith(b"READY")
        print(token.decode(), flush=True)
        if comparison:
            print(
                json.dumps(
                    {
                        "mc-main": service(direct=True),
                        "voice": service(udp=True, direct=True),
                        "pack": service(bulk=True, direct=True),
                    }
                ),
                flush=True,
            )
        end = time.monotonic() + 185 + soak
        while proc.poll() is None and time.monotonic() < end:
            if select.select([sys.stdin], [], [], 1)[0]:
                break
    finally:
        proc.terminate()
        proc.wait(5)
        os.chdir("/")
