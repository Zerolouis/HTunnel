"""Disposable V1 LAN fixture. Read server executable via stdin; close stdin to stop."""

import hashlib
import os
import select
import socket
import subprocess as sp
import sys
import tempfile
import threading
import time
from pathlib import Path


def worker(conn):
    with conn:
        conn.settimeout(10)
        conn.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
        cmd = conn.recv(1)
        if cmd == b"E":
            while buf := conn.recv(160):
                conn.sendall(buf)
        elif cmd in (b"W", b"B"):
            seconds = 2 if cmd == b"W" else duration
            block = os.urandom(65536)
            count = 0
            stop = time.monotonic() + seconds
            while time.monotonic() < stop:
                conn.sendall(block)
                count += len(block)
            conn.sendall(count.to_bytes(8, "big"))


address = sys.argv[1]
duration = int(sys.argv[2])
assert duration in (2, 30)
size = int(sys.argv[3])
assert 0 < size < 16000000
payload = sys.stdin.buffer.read(size)
assert hashlib.sha256(payload).hexdigest() == sys.argv[4]
with (
    tempfile.TemporaryDirectory(prefix="htunnel-r1-") as tmp,
    socket.socket() as backend,
):
    os.chdir(tmp)
    Path("srv").write_bytes(payload)
    os.chmod("srv", 0o700)

    def ctl(*args):
        return sp.run(
            ["./srv", *args], check=True, capture_output=True, timeout=10
        ).stdout.strip()

    ctl("init")
    with socket.socket() as available:
        available.bind((address, 0))
        port = available.getsockname()[1]
    backend.bind(("127.0.0.1", 0))
    backend.listen(4)
    cfg = Path("config.yaml")
    text = (
        cfg.read_text()
        .split("  - id: voice")[0]
        .replace("127.0.0.1:22222", f"{address}:{port}")
        .replace(":25565", ":" + str(backend.getsockname()[1]))
        .replace("policy: preferred", "policy: dynamic")
    )
    cfg.write_text(text)
    ctl("group-create", "--name", "test", "--apps", "mc-main")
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
    server = sp.Popen(["./srv", "serve"], stdout=sp.PIPE)
    try:
        assert server.stdout.readline().startswith(b"READY")
        print(token.decode("ascii"), flush=True)
        limit = time.monotonic() + 600
        while time.monotonic() < limit and server.poll() is None:
            readable, _, _ = select.select([backend, sys.stdin], [], [], 1)
            if sys.stdin in readable:
                break
            if backend in readable:
                conn, _ = backend.accept()
                threading.Thread(target=worker, args=(conn,), daemon=True).start()
    finally:
        server.terminate()
        server.wait(8)
        os.chdir("/")
