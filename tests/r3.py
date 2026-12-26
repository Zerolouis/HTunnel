"""Windows R2/R3 integration: isolated home, disposable V1 credentials, loopback only."""

import concurrent.futures as cf
import contextlib
import errno
import json
import secrets
import socket
import subprocess as sp
import sys
import tempfile
import threading
import time
from pathlib import Path

from e2e import ROOT, SERVER, bind, choose, tcp_echo, udp_echo
from r1 import process

OUT = ROOT / "dist/cli"
CLI = OUT / "htunnel.exe"
HOST = OUT / "htunneld.exe"
ADDR = "127.0.0.1"


def until(f, timeout=6):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        v = f()
        if v:
            return v
        time.sleep(0.08)
    raise AssertionError("condition timed out: " + str(f))


class Peer:
    def __init__(self, name, token=""):
        self.name = name
        self.events = []
        # A Windows listener can announce READY just before Accept makes the
        # first pipe available. Only retry opening, never replay an RPC.
        deadline = time.monotonic() + 2
        while True:
            try:
                self.f = open(name, "r+b", buffering=0)
                break
            except OSError as exc:
                if (
                    exc.errno not in (errno.EINVAL, errno.ENOENT, errno.EBUSY)
                    or time.monotonic() >= deadline
                ):
                    raise
                time.sleep(0.025)
        self.id = 0
        result = self.call("hello", version=1, resumeToken=token)
        self.token = result["resumeToken"]
        self.daemon = result["daemonId"]

    def close(self):
        self.f.close()

    def read(self, n):
        buf = b""
        while len(buf) < n:
            b = self.f.read(n - len(buf))
            if not b:
                raise EOFError("pipe disconnected")
            buf += b
        return buf

    def call(self, op, expect=None, **kw):
        self.id += 1
        data = json.dumps(
            dict(jsonrpc="2.0", id=self.id, method=op, params=kw)
        ).encode()
        self.f.write(len(data).to_bytes(4, "big") + data)
        while True:
            size = int.from_bytes(self.read(4), "big")
            assert 0 < size <= 262144
            reply = json.loads(self.read(size))
            if "method" in reply:
                assert reply["method"] == "status.changed"
                self.events.append(reply["params"])
                continue
            assert reply["id"] == self.id
            if expect:
                assert reply.get("error", {}).get("data", {}).get("reason") == expect, (
                    op,
                    expect,
                    reply.get("error"),
                )
                return
            if "error" in reply:
                raise AssertionError((op, reply["error"]))
            return reply["result"]

    def status(self):
        return self.call("status.get")

    def tunnel(self):
        return self.status()["tunnel"]

    def acquire(self, id, *ids, optional=None, expect=None):
        return self.call(
            "session.acquire",
            profileId="test",
            requestId=id,
            required=list(ids),
            optional=optional or [],
            expect=expect,
        )


@contextlib.contextmanager
def daemon(tmp, auto=False):
    p = sp.Popen(
        [
            HOST,
            "run",
            "--profiles",
            str(Path(tmp) / "profiles"),
            *(["--auto"] if auto else []),
        ],
        cwd=tmp,
        stdout=sp.PIPE,
        stderr=sp.PIPE,
    )
    try:
        line = p.stdout.readline().decode().split()
        if len(line) != 4:
            raise RuntimeError(
                "Test daemon unavailable. A different instance may be active."
            )
        assert line[0] == "READY" and int(line[2]) == p.pid
        yield p, line[1]
    finally:
        if p.poll() is None:
            p.terminate()
        p.wait(5)
        p.stdout.close()
        p.stderr.close()


def stop(p):
    if p.poll() is None:
        p.terminate()
    p.wait(timeout=4)


def child(stack):
    p = sp.Popen([sys.executable, "-c", "import time; time.sleep(180)"])
    stack.callback(stop, p)
    return p


def exercise():
    with (
        tempfile.TemporaryDirectory(prefix="HTunnel R3 测试 ") as tmp,
        contextlib.ExitStack() as stack,
    ):
        tcp, udp, other = [stack.enter_context(bind(x)) for x in [False, True, True]]
        tcp.listen()
        for sock, fn in [(tcp, tcp_echo), (udp, udp_echo), (other, udp_echo)]:
            threading.Thread(target=fn, args=(sock,), daemon=True).start()

        def server(*args):
            return sp.run(
                [SERVER, *args], cwd=tmp, capture_output=True, check=True, timeout=10
            ).stdout.strip()

        def start():
            return stack.enter_context(process([SERVER, "serve"], tmp))[0]

        server("init")
        hs = choose()
        cfg = Path(tmp) / "config.yaml"
        text = (
            cfg.read_text(encoding="utf8")
            .replace(":22222", f":{hs}")
            .replace(":25565", f":{tcp.getsockname()[1]}")
            .replace(":24454", f":{udp.getsockname()[1]}")
            .replace("policy: fixed", "policy: dynamic")
            .replace("policy: preferred", "policy: dynamic")
            .replace("udp_idle_timeout: 90s", "udp_idle_timeout: 3s")
        )
        for name, proto, target, lane, policy in [
            ("voice-two", "udp", other, "voice", "dynamic"),
            ("collision", "tcp", tcp, "game", "fixed"),
            ("pack", "tcp", tcp, "bulk", "dynamic"),
        ]:
            text += f"""
  - id: {name}
    name: {name}
    kind: generic
    protocol: {proto}
    target: "127.0.0.1:{target.getsockname()[1]}"
    default_local_port: {target.getsockname()[1]}
    lane: {lane}
    port_policy: {policy}
"""
        cfg.write_text(text, encoding="utf8")
        server(
            "group-create",
            "--name",
            "test",
            "--apps",
            "mc-main,voice,voice-two,collision,pack",
        )
        text = cfg.read_text(encoding="utf8")
        srv = start()
        proc, name = stack.enter_context(daemon(tmp))

        def peer(token=""):
            x = Peer(name, token)
            stack.callback(x.close)
            return x

        a, b = peer(), peer()
        assert a.daemon == b.daemon
        secret = "口令-" + secrets.token_hex(14)
        invite = server(
            "group-export", "--name", "test", "--host", "localhost", "--port", str(hs)
        ).decode()

        def register(x):
            x.call("profile.import", profileId="test", invite=invite, passphrase=secret)

        a.call(
            "profile.import",
            profileId="../escape",
            invite=invite,
            passphrase=secret,
            expect="INVALID_PARAMS",
        )
        register(a)
        assert a.call("profile.list")["profiles"] == ["test"]

        def unlock(x):
            return x.call("profile.unlock", profileId="test", passphrase=secret)

        a.call(
            "profile.unlock",
            profileId="test",
            passphrase="wrong",
            expect="UNLOCK_FAILED",
        )
        unlock(a)
        a.call("events.subscribe")
        a.acquire("rollback", "mc-main", "collision", expect="PORT_IN_USE")
        assert not a.tunnel()["endpoints"]
        with cf.ThreadPoolExecutor(2) as pool:
            fa = pool.submit(
                a.acquire,
                "shared",
                "mc-main",
                "voice",
                "voice-two",
                "pack",
                optional=["missing"],
            )
            fb = pool.submit(b.acquire, "shared", "mc-main")
            first, second = fa.result(), fb.result()
        assert first["endpoints"][-1]["state"] == "UNAVAILABLE"
        la, lb = first["leaseId"], second["leaseId"]
        assert (
            a.acquire(
                "shared", "mc-main", "voice", "voice-two", "pack", optional=["missing"]
            )["leaseId"]
            == la
        )
        a.acquire("shared", "voice", expect="REQUEST_CONFLICT")
        b.call(
            "profile.unlock",
            profileId="other",
            passphrase=secret,
            expect="PROFILE_BUSY",
        )
        b.call("session.release", leaseId=la, expect="NOT_OWNER")
        a.call("session.stopAll", confirm=False, expect="CONFIRM_REQUIRED")

        def mapping(x):
            return {v["id"]: v for v in x.tunnel()["endpoints"]}

        until(lambda: mapping(a)["voice"]["state"] == "ready")
        current = mapping(a)
        ports = {k: v["port"] for k, v in current.items()}
        assert (
            current["mc-main"]["references"] == 2
            and current["pack"]["state"] == "standby"
        )
        assert second["endpoints"][0]["port"] == ports["mc-main"]
        assert b.call("session.release", leaseId=lb)["released"]
        assert not b.call("session.release", leaseId=lb)["released"]
        assert mapping(a)["mc-main"]["references"] == 1
        print(
            "PASS profile validation, atomic rollback, concurrent sharing, idempotency, isolated release",
            flush=True,
        )

        def tcp_check(service="mc-main"):
            with socket.create_connection((ADDR, ports[service]), timeout=8) as s:
                data = secrets.token_bytes(220000)
                s.sendall(data)
                s.shutdown(socket.SHUT_WR)
                assert s.makefile("rb").read() == data

        tcp_check()
        tcp_check("pack")
        assert all(x["state"] == "online" for x in a.tunnel()["lanes"].values())
        x, y = [stack.enter_context(bind(True)) for _ in range(2)]
        for size in [160, 0, 16384]:
            expected = {}
            for sock in (x, y):
                for id in ["voice", "voice-two"]:
                    msg = secrets.token_bytes(size)
                    expected[sock, ports[id]] = msg
                    sock.sendto(msg, (ADDR, ports[id]))
            for sock in (x, y):
                for _ in range(2):
                    data, src = sock.recvfrom(65535)
                    assert data == expected.pop((sock, src[1]))
            assert not expected
        x.sendto(bytes(16385), (ADDR, ports["voice"]))
        x.sendto(b"ok", (ADDR, ports["voice"]))
        assert x.recv(65535) == b"ok"
        assert a.tunnel()["udpDropped"] >= 1
        assert a.tunnel()["udpFlows"] == 4
        until(lambda: a.tunnel()["udpFlows"] == 0, 6)
        print(
            "PASS game/voice/lazy bulk, TCP half-close, UDP multi-source and multi-service, 0/16384/oversize, idle GC",
            flush=True,
        )
        # An orphan can resume only during the grace period. PID handoff survives pipe closure.
        token = b.token
        orphan = b.acquire("orphan", "voice")
        b.close()
        time.sleep(0.2)
        b = peer(token)
        assert b.acquire("orphan", "voice")["leaseId"] == orphan["leaseId"]
        b.close()
        until(lambda: mapping(a)["voice"]["references"] == 1, 7)
        print("PASS resume and orphan reclamation", flush=True)
        c = peer()
        target = child(stack)
        lease = c.acquire("attach", "mc-main")
        c.call(
            "session.attachProcess",
            leaseId=lease["leaseId"],
            pid=target.pid,
            startedAtMs=1,
            expect="PROCESS_MISMATCH",
        )
        c.call("session.release", leaseId=lease["leaseId"])
        for game in (target, child(stack)):
            r = sp.run(
                [CLI, "attach", "test", str(game.pid), "mc-main"],
                cwd=tmp,
                capture_output=True,
                timeout=8,
            )
            assert r.returncode == 0, r.stderr
        assert mapping(a)["mc-main"]["references"] == 3
        stop(target)
        until(lambda: mapping(a)["mc-main"]["references"] == 2)
        tcp_check()
        stop(game)
        until(lambda: mapping(a)["mc-main"]["references"] == 1)
        print(
            "PASS rejected wrong creation time; two process handoffs survived launcher exit and released separately",
            flush=True,
        )
        old = stack.enter_context(
            socket.create_connection((ADDR, ports["mc-main"]), timeout=5)
        )
        old.sendall(b"x")
        assert old.recv(1) == b"x"
        cfg.write_text("invalid: policy", encoding="utf8")
        time.sleep(1.4)
        old.sendall(b"y")
        assert old.recv(1) == b"y"
        cfg.write_text(text.replace("- voice\n", "\n"), encoding="utf8")
        until(lambda: mapping(a)["voice"]["state"] == "UNAVAILABLE", 19)
        old.sendall(b"z")
        assert old.recv(1) == b"z"
        cfg.write_text(text, encoding="utf8")
        until(lambda: mapping(a)["voice"]["state"] == "ready", 19)
        ports["voice"] = mapping(a)["voice"]["port"]
        assert mapping(a)["mc-main"]["port"] == ports["mc-main"]
        print(
            "PASS invalid-config rollback and live service withdrawal/return without losing game stream",
            flush=True,
        )
        stop(srv)
        until(lambda: a.tunnel()["state"] == "reconnecting")
        try:
            assert not old.recv(10)
        except ConnectionResetError:
            pass
        x.sendto(b"old", (ADDR, ports["voice"]))
        time.sleep(0.3)
        mark = time.monotonic()
        srv = start()
        until(
            lambda: all(
                mapping(a)[key]["state"] == "ready" for key in ["voice", "mc-main"]
            ),
            15,
        )
        assert all(mapping(a)[key]["port"] == n for key, n in ports.items())
        tcp_check()
        tcp_check("pack")
        x.sendto(b"fresh", (ADDR, ports["voice"]))
        assert x.recv(256) == b"fresh"
        print(
            "PASS restart, stable ports, fresh UDP, recovered in",
            round(time.monotonic() - mark, 3),
            "s",
            flush=True,
        )
        assert a.events and all(
            e["sequence"] < f["sequence"] for e, f in zip(a.events, a.events[1:])
        )
        assert secret not in str(a.events) and invite not in str(a.events)
        a.call("session.stopAll", confirm=True)
        assert not a.tunnel()["endpoints"]
        unlock(a)
        a.acquire("revocation", "mc-main")
        device = server("devices").split()[0]
        server("revoke", device)
        until(lambda: a.tunnel()["state"] == "locked", 12)
        assert a.tunnel()["reason"] == "AUTH_DENIED"
        print(
            "PASS ordered events, confirmed stop all, live device revocation stops retries",
            flush=True,
        )
        stop(proc)
        with daemon(tmp, True) as (restarted, newname):
            new = Peer(newname)
            assert new.daemon != a.daemon and not new.status()["leases"]
            new.close()
            assert restarted.wait(timeout=14) == 0
        print("PASS daemon restart, no stale leases, idle exit", flush=True)


if __name__ == "__main__":
    exercise()
