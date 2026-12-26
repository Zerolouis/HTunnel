"""V1 black-box checks using disposable devices and loopback-only echo services."""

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

ROOT = Path(__file__).resolve().parent.parent
SERVER = ROOT / "dist/server/tunnelsrv.exe"
JAVA = ["java", "-jar", str(ROOT / "dist/v1/htunnel.jar")]
if "--hmcl" in sys.argv:
    JAVA = ["java", "-cp", str(ROOT / "dist/HMCL-HTunnel.jar"), "htunnel.Cli"]


def bind(udp=False, address="127.0.0.1"):
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM if udp else socket.SOCK_STREAM)
    s.bind((address, 0))
    s.settimeout(2)
    return s


def choose(udp=False):
    with bind(udp) as temp:
        return temp.getsockname()[1]


def tcp_echo(l):
    def echo(conn):
        try:
            with conn:
                while data := conn.recv(32768):
                    conn.sendall(data)
        except OSError:
            pass

    while True:
        try:
            s, _ = l.accept()
        except TimeoutError:
            continue
        except OSError:
            break
        threading.Thread(target=echo, args=(s,), daemon=True).start()


def udp_echo(l):
    while True:
        try:
            data, addr = l.recvfrom(65535)
            l.sendto(data, addr)
        except TimeoutError:
            continue
        except OSError:
            break


def check():
    with (
        tempfile.TemporaryDirectory(prefix="htunnel-test-") as tmp,
        bind() as tcp,
        bind(True) as udp,
        contextlib.ExitStack() as stop,
    ):
        tcp.listen()
        for f, s in [(tcp_echo, tcp), (udp_echo, udp)]:
            threading.Thread(target=f, args=(s,), daemon=True).start()
        password = secrets.token_hex(16)
        hs = choose()
        localudp = choose(True)

        def server(*args):
            r = sp.run([SERVER, *args], cwd=tmp, capture_output=True, timeout=12)
            if r.returncode:
                raise RuntimeError(r.stderr.decode(errors="replace"))
            return r.stdout.decode().strip()

        def cli(op, profile, secret, ok=True):
            r = sp.run(
                [*JAVA, op, profile],
                cwd=tmp,
                input=(secret + "\n").encode(),
                capture_output=True,
                timeout=25,
            )
            if (r.returncode == 0) != ok:
                raise RuntimeError(
                    op
                    + " unexpected exit: "
                    + r.stderr.decode(errors="replace").replace(password, "<secret>")[
                        -1500:
                    ]
                )
            return r.stdout.decode().strip()

        def start(cmd, stdin=None):
            p = sp.Popen(
                cmd,
                cwd=tmp,
                stdout=sp.PIPE,
                stderr=sp.STDOUT,
                stdin=sp.PIPE,
                text=True,
                encoding="utf8",
                errors="replace",
            )

            def finish():
                if p.poll() is None:
                    p.kill()
                p.wait(8)
                p.stdin.close()
                p.stdout.close()

            stop.callback(finish)
            if stdin:
                p.stdin.write(stdin + "\n")
                p.stdin.flush()
            lines = queue.Queue()

            def read():
                for line in p.stdout:
                    lines.put(line.strip())
                lines.put(None)

            threading.Thread(target=read, daemon=True).start()
            data = []
            while True:
                line = lines.get(timeout=25)
                if line is None:
                    raise RuntimeError(str(data[-4:]))
                data.append(line)
                if line.startswith("READY"):
                    break
            return p, data

        server("init")
        path = Path(tmp) / "config.yaml"
        txt = (
            path.read_text(encoding="utf8")
            .replace(":22222", ":" + str(hs))
            .replace("25565", str(tcp.getsockname()[1]))
            .replace(":24454", ":" + str(udp.getsockname()[1]))
            .replace("port: 24454", "port: " + str(localudp))
        )
        path.write_text(txt, encoding="utf8")
        server("group-create", "--name", "test", "--apps", "mc-main,voice")
        server("group-create", "--name", "restricted", "--apps", "mc-main")
        txt = path.read_text(encoding="utf8")
        srv, _ = start([SERVER, "serve"])
        invite = server("group-export", "--format", "v1", "--name", "test", "--port", str(hs))
        i = invite.index("fp=") + 3
        bad = invite[:i] + ("A" if invite[i] != "A" else "B") + invite[i + 1 :]
        cli("import", "wrong-host", bad + "\n" + password, False)
        device = cli("import", "alice", invite + "\n" + password).split()[-1]
        assert device.startswith("dev-") and device in server("devices")
        assert invite not in Path(tmp, "alice/profile.json").read_text()
        assert device != cli("import", "second", invite + "\n" + password).split()[-1]
        cli("list", "alice", "wrong-password-for-test", False)
        manifest = json.loads(cli("list", "alice", password))
        assert [s["id"] for s in manifest["services"]] == ["mc-main", "voice"]
        print(
            "PASS host pin, import, shared file, encrypted key, manifest + ping",
            flush=True,
        )
        limited = server(
            "group-export", "--format", "v1", "--name", "restricted", "--port", str(hs)
        )
        cli("import", "limited", limited + "\n" + password)
        restricted = json.loads(cli("list", "limited", password))
        assert [s["id"] for s in restricted["services"]] == ["mc-main"]
        print("PASS group-filtered second device", flush=True)
        p, lines = start([*JAVA, "start", "alice"], password)
        port = int(
            next(l for l in lines if l.startswith("BOUND mc-main ")).rsplit(":", 1)[1]
        )
        assert port != tcp.getsockname()[1]

        def echo():
            with socket.create_connection(("127.0.0.1", port), timeout=4) as conn:
                data = secrets.token_bytes(220000)
                conn.sendall(data)
                conn.shutdown(socket.SHUT_WR)
                result = conn.makefile("rb").read()
                assert result == data, (len(result), len(data))

        echo()
        print("PASS TCP fallback + 220000-byte half-close", flush=True)
        with bind(True) as a, bind(True) as b:
            for n in [73, 0, 16384]:
                values = {t: secrets.token_bytes(n) for t in (a, b)}
                for t, msg in values.items():
                    t.sendto(msg, ("127.0.0.1", localudp))
                for t, msg in values.items():
                    response, addr = t.recvfrom(65535)
                    assert response == msg and addr[1] == localudp
        print("PASS UDP boundary sizes and two independent clients", flush=True)
        with socket.create_connection(("127.0.0.1", port), timeout=5) as stream:
            stream.sendall(b"hello")
            assert stream.recv(5) == b"hello"
            path.write_text("not: a valid policy", encoding="utf8")
            time.sleep(1.4)
            stream.sendall(b"alive")
            assert stream.recv(5) == b"alive"
            partial = txt.replace("- voice\n", "\n")
            path.write_text(partial, encoding="utf8")
            time.sleep(1.5)
            assert len(json.loads(cli("list", "alice", password))["services"]) == 1
            stream.sendall(b"alive")
            assert stream.recv(5) == b"alive"
            path.write_text(txt, encoding="utf8")
            print(
                "PASS invalid reload rollback; voice removal preserved active game TCP",
                flush=True,
            )
        srv.kill()
        srv.wait(5)
        time.sleep(1.3)
        srv, _ = start([SERVER, "serve"])
        for attempt in range(15):
            try:
                echo()
                break
            except (AssertionError, OSError):
                if attempt == 14:
                    raise
                time.sleep(0.5)
        print("PASS reconnect, same local port", flush=True)
        server("revoke", device)
        p.wait(9)
        cli("list", "alice", password, False)
        assert len(json.loads(cli("list", "limited", password))["services"]) == 1
        print("PASS revoked device closed and second device still authorized")


if __name__ == "__main__":
    check()
