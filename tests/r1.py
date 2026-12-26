"""Isolated V1 compatibility tests; all keys and invites are disposable."""

import contextlib
import json
import queue
import secrets
import socket
import subprocess as sp
import sys
import tempfile
import threading
import time
from pathlib import Path

from e2e import JAVA, ROOT, SERVER, bind, choose, tcp_echo

GO = [str(ROOT / "dist/r1/htunnel.exe")]


def cli(cmd, args, secret, ok=True, dir=None):
    r = sp.run(
        [*cmd, *args], input=secret + b"\n", capture_output=True, cwd=dir, timeout=25
    )
    if (r.returncode == 0) != ok:
        raise RuntimeError(f"{args[0]} unexpected exit code {r.returncode}")
    return r.stdout.strip()


@contextlib.contextmanager
def process(cmd, dir, secret=None):
    p = sp.Popen(cmd, stdin=sp.PIPE, stdout=sp.PIPE, stderr=sp.STDOUT, cwd=dir)
    q = queue.Queue()

    def drain():
        for line in p.stdout:
            q.put(line.decode(errors="replace").strip())
        q.put(None)

    t = threading.Thread(target=drain, daemon=True)
    t.start()
    try:
        if secret is not None:
            p.stdin.write(secret + b"\n")
            p.stdin.flush()
        port = None
        while True:
            s = q.get(timeout=25)
            if s is None:
                raise RuntimeError("process stopped before READY")
            if s.startswith("FAILED"):
                raise RuntimeError(s[:250])
            if s.startswith("BOUND "):
                port = int(s.rsplit(":", 1)[1])
            if s.startswith("READY"):
                break
        yield p, port
    finally:
        if p.poll() is None:
            p.terminate()
        p.wait(6)
        t.join(2)
        p.stdin.close()
        p.stdout.close()


def check():
    with tempfile.TemporaryDirectory() as raw, bind() as backend, bind() as download:
        tmp = Path(raw)
        backend.listen()
        download.listen()
        threading.Thread(target=tcp_echo, args=(backend,), daemon=True).start()
        data = secrets.token_bytes(524291)
        reverse = []

        def send():
            with download.accept()[0] as conn:
                conn.settimeout(5)
                conn.sendall(data)
                conn.shutdown(socket.SHUT_WR)
                reverse.append(conn.recv(5))

        hs = choose()

        def ctl(*args):
            return sp.run(
                [SERVER, *args], cwd=tmp, capture_output=True, check=True, timeout=12
            ).stdout.strip()

        ctl("init")
        path = tmp / "config.yaml"
        text = (
            path.read_text(encoding="utf8")
            .replace(":22222", ":" + str(hs))
            .replace("25565", str(backend.getsockname()[1]))
        )
        text += f"""
  - id: download
    name: download
    kind: generic
    protocol: tcp
    target: "127.0.0.1:{download.getsockname()[1]}"
    default_local_port: 30999
    lane: game
    port_policy: dynamic
  - id: collision
    name: collision
    kind: generic
    protocol: tcp
    target: "127.0.0.1:{backend.getsockname()[1]}"
    default_local_port: {backend.getsockname()[1]}
    lane: game
    port_policy: fixed
"""
        path.write_text(text, encoding="utf8")
        pw = ("临时联机-" + secrets.token_hex(16)).encode()

        ctl(
            "group-create",
            "--name",
            "test",
            "--apps",
            "mc-main,voice,download,collision",
        )
        text = path.read_text(encoding="utf8")

        def invite():
            return ctl(
                "group-export",
                "--format",
                "v1",
                "--name",
                "test",
                "--port",
                str(hs),
                "--default-service",
                "mc-main",
            )

        with process([SERVER, "serve"], tmp) as (srv, _):
            link = invite()
            i = link.index(b"fp=") + 3
            bad = link[:i] + (b"A" if link[i : i + 1] != b"A" else b"B") + link[i + 1 :]
            cli(GO, ["import", "go"], bad + b"\n" + pw, False, tmp)
            assert not (tmp / "go/profile.json").exists()
            dev = cli(GO, ["import", "go"], link + b"\n" + pw, dir=tmp).split()[-1]
            assert dev in ctl("devices")
            assert (
                link.split(b"i=")[1].split(b"&")[0]
                not in (tmp / "go/profile.json").read_bytes()
            )
            cli(GO, ["import", "again"], link + b"\n" + pw, dir=tmp)
            cli(GO, ["list", "go"], b"bad-password", False, tmp)
            print(
                "PASS pin mismatch, retry, shared config, locked key",
                flush=True,
            )
            cli(JAVA, ["import", "java"], invite() + b"\n" + pw, dir=tmp)
            for profile in ["go", "java"]:
                before = (tmp / profile / "device.key").read_bytes()
                a = json.loads(cli(JAVA, ["list", profile], pw, dir=tmp))
                b = json.loads(cli(GO, ["list", profile], pw, dir=tmp))
                assert [x["id"] for x in a["services"]] == [
                    x["id"] for x in b["services"]
                ]
                assert (
                    a["revision"] == b["revision"]
                    and before == (tmp / profile / "device.key").read_bytes()
                )
                print(
                    "PASS Java+Go unlock, manifest, ping on " + profile + " key",
                    flush=True,
                )
            for service in ["collision", "voice", "absent"]:
                cli(GO, ["start", "go", service], pw, False, tmp)
            with process([*GO, "start", "java"], tmp, pw) as (_, port):
                assert port != backend.getsockname()[1]
                with socket.create_connection(("127.0.0.1", port), timeout=5) as s:
                    s.sendall(data)
                    s.shutdown(socket.SHUT_WR)
                    assert s.makefile("rb").read() == data
            print(
                "PASS fixed collision, preferred fallback, service filter, client EOF",
                flush=True,
            )
            worker = threading.Thread(target=send, daemon=True)
            with process([*GO, "start", "go", "download"], tmp, pw) as (proc, port):
                worker.start()
                with socket.create_connection(("127.0.0.1", port), timeout=5) as s:
                    assert s.makefile("rb").read() == data
                    s.sendall(b"after")
                    s.shutdown(socket.SHUT_WR)
                worker.join(6)
                assert reverse == [b"after"]
            print(
                "PASS dynamic port and server-first EOF with reverse response",
                flush=True,
            )
            with process([*GO, "start", "go"], tmp, pw) as (proc, port):
                with socket.create_connection(("127.0.0.1", port), timeout=6) as s:
                    s.sendall(b"hi")
                    assert s.recv(2) == b"hi"
                    ctl("revoke", dev)
                    assert proc.wait(6) != 0
                    try:
                        assert not s.recv(1)
                    except ConnectionResetError:
                        pass
            cli(GO, ["list", "go"], pw, False, tmp)
            cli(GO, ["list", "java"], pw, True, tmp)
            print("PASS active revocation and second device isolation")
            if "--idle" in sys.argv:
                # Alpha closes connections after 50 seconds without a control request.
                with process([*GO, "start", "java"], tmp, pw) as (proc, port):
                    time.sleep(53)
                    with socket.create_connection(
                        ("127.0.0.1", port), timeout=5
                    ) as conn:
                        conn.sendall(b"ping")
                        assert conn.makefile("rb").read(4) == b"ping"
                    print("PASS heartbeats across 53 seconds of idle time", flush=True)
                    path.write_text(
                        text.replace("- mc-main\n", "- replaced\n").replace(
                            "- id: mc-main", "- id: replaced"
                        ),
                        encoding="utf8",
                    )
                    assert proc.wait(timeout=19) != 0
                    print("PASS stopped on withdrawal of selected service", flush=True)


if __name__ == "__main__":
    check()
