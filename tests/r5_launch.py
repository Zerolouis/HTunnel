"""Check the HMCL command builder and follow a real, isolated JVM after parent exit."""

import contextlib
import hashlib
import os
import shutil
import socket
import subprocess as sp
import sys
import tempfile
import threading
import time
import zipfile
from pathlib import Path

from e2e import ROOT, SERVER, bind, choose, tcp_echo, udp_echo
from hmcl_ui import absent, name
from r1 import process
from r3 import HOST, Peer, daemon, until


def conflicts(tmp, env, jar):
    with zipfile.ZipFile(jar) as archive:
        if HOST.read_bytes() == archive.read("assets/htunnel/htunneld.exe"):
            raise ValueError("This check requires a distinct, older CLI daemon binary")
    with daemon(tmp) as (original, pipe), contextlib.closing(Peer(pipe)) as peer:
        before = peer.status()["daemonId"]
        sp.run(
            [
                "java",
                "--enable-native-access=ALL-UNNAMED",
                "-Duser.home=" + str(tmp),
                "-cp",
                str(tmp) + os.pathsep + str(jar),
                "R5Launch",
                "--reject-old",
            ],
            env=env,
            cwd=tmp,
            check=True,
            timeout=20,
        )
        assert original.poll() is None and peer.status()["daemonId"] == before
        assert not peer.status()["leases"] and not peer.call("profile.list")["profiles"]
        print("PASS existing daemon unchanged, no leases or registration")


def exercise():
    if not absent():
        raise RuntimeError("Refusing to use another daemon's sessions")
    with (
        tempfile.TemporaryDirectory(prefix="R5 游戏参数 ") as raw,
        contextlib.ExitStack() as stack,
    ):
        tmp = Path(raw)
        env = dict(os.environ, USERPROFILE=raw, HOME=raw, LOCALAPPDATA=raw)
        jar = tmp / "HMCL-HTunnel.exe"
        shutil.copyfile(ROOT / "release/hmcl" / jar.name, jar)
        with zipfile.ZipFile(jar) as archive:
            digest = archive.read("assets/htunnel/htunneld.sha256").decode().strip()
            core = archive.read("assets/htunnel/htunneld.exe")
        assert hashlib.sha256(core).hexdigest() == digest
        cached = tmp / "HTunnel/bin" / digest / "htunneld.exe"
        cached.parent.mkdir(parents=True)
        cached.write_bytes(b"incomplete cache")
        sp.run(
            [
                "javac",
                "--release",
                "17",
                "-d",
                tmp,
                "-cp",
                jar,
                ROOT / "tests/R5Launch.java",
                ROOT / "tests/R5Child.java",
            ],
            cwd=tmp,
            check=True,
            timeout=30,
        )
        sp.run(
            ["jar", "--create", "--file", "probe.jar", "R5Child.class"],
            cwd=tmp,
            check=True,
            timeout=10,
        )

        if "--conflict" in sys.argv:
            conflicts(tmp, env, jar)

        def ctl(*args):
            return sp.run(
                [SERVER, *args], cwd=tmp, capture_output=True, check=True, timeout=8
            ).stdout.strip()

        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as check:
            check.setsockopt(socket.SOL_SOCKET, socket.SO_EXCLUSIVEADDRUSE, 1)
            check.bind(("127.0.0.1", 24454))
        tcp = stack.enter_context(bind(address="127.0.0.2"))
        voice = stack.enter_context(socket.socket(socket.AF_INET, socket.SOCK_DGRAM))
        voice.bind(("127.0.0.2", 24454))
        voice.settimeout(2)
        tcp.listen()
        for sock, fn in [(tcp, tcp_echo), (voice, udp_echo)]:
            threading.Thread(target=fn, args=(sock,), daemon=True).start()
        ctl("init")
        ssh = choose()
        cfg = tmp / "config.yaml"
        cfg.write_text(
            cfg.read_text(encoding="utf8")
            .replace(":22222", f":{ssh}")
            .replace("127.0.0.1:25565", f"127.0.0.2:{tcp.getsockname()[1]}")
            .replace("127.0.0.1:24454", f"127.0.0.2:{voice.getsockname()[1]}")
            .replace("policy: preferred", "policy: dynamic"),
            encoding="utf8",
        )
        ctl("group-create", "--name", "test", "--apps", "mc-main,voice")
        stack.enter_context(process([SERVER, "serve"], tmp))
        invite = ctl(
            "group-export", "--name", "test", "--host", "localhost", "--port", str(ssh)
        )
        try:
            sp.run(
                [
                    "java",
                    "--enable-native-access=ALL-UNNAMED",
                    "-Duser.home=" + raw,
                    "-cp",
                    raw + os.pathsep + str(jar),
                    "R5Launch",
                    "--live",
                ],
                cwd=tmp,
                env=env,
                check=True,
                timeout=40,
                input=invite + b"\n",
            )
            assert cached.read_bytes() == core
            print("PASS repaired damaged daemon cache from standalone EXE")
            with contextlib.closing(Peer(name)) as peer:
                until(lambda: len(peer.status()["leases"]) == 1)
                lease = peer.status()["leases"][0]
                assert lease["pid"] > 0 and set(lease["services"]) == {
                    "mc-main",
                    "voice",
                }
                # Exceed the orphan grace interval so a dangling UI lease cannot pass.
                time.sleep(5.5)
                assert peer.status()["leases"] == [lease]
                until(
                    lambda: all(
                        e["state"] == "ready" for e in peer.tunnel()["endpoints"]
                    )
                )
                endpoints = {e["id"]: e["port"] for e in peer.tunnel()["endpoints"]}
                assert endpoints["voice"] == 24454 and endpoints["mc-main"] > 0
                print(
                    "PASS launcher exited and process ownership survived the 5s grace interval"
                )
                (tmp / "proceed").touch()
                until(lambda: (tmp / "received").is_file(), 10)
                until(lambda: peer.tunnel()["state"] == "locked", 6)
                assert not peer.status()["leases"] and not peer.tunnel()["endpoints"]
                print(
                    "PASS child used Quick Play address and fixed UDP 24454; both released on exit"
                )
        finally:
            (tmp / "proceed").touch()
            until(absent, 50)
            time.sleep(0.3)
        assert not (tmp / "servers.dat").exists()
        print("PASS automatic daemon exit and no server-list edit")


if __name__ == "__main__":
    exercise()
