"""Smoke-test the real CLI and companion with a disposable user profile."""

import concurrent.futures as cf
import ctypes
import json
import os
import re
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
from r1 import process
from r3 import ADDR, CLI, HOST, stop, until


def reject_anonymous(name):
    """Exercise the live DACL with a different Windows identity, no account creation."""
    adv = ctypes.WinDLL("advapi32", use_last_error=True)
    kernel = ctypes.WinDLL("kernel32", use_last_error=True)
    kernel.GetCurrentThread.restype = ctypes.c_void_p
    kernel.CreateFileW.restype = ctypes.c_void_p
    thread = ctypes.c_void_p(kernel.GetCurrentThread())
    if not adv.ImpersonateAnonymousToken(thread):
        raise ctypes.WinError(ctypes.get_last_error())
    try:
        handle = kernel.CreateFileW(name, 0xC0000000, 0, None, 3, 0, None)
        error = ctypes.get_last_error()
    finally:
        if not adv.RevertToSelf():
            raise ctypes.WinError(ctypes.get_last_error())
    if handle != ctypes.c_void_p(-1).value:
        kernel.CloseHandle(ctypes.c_void_p(handle))
        raise AssertionError("unexpected anonymous access")
    assert error == 5, error
    print("PASS anonymous Windows identity denied by pipe ACL")


def check(package=False):
    sid = (
        re.search(
            rb"S-1-5-[0-9-]+", sp.check_output(["whoami", "/user", "/fo", "csv", "/nh"])
        )
        .group()
        .decode()
    )
    name = r"\\.\pipe\HTunnel-v1-" + sid
    wait = ctypes.WinDLL("kernel32", use_last_error=True).WaitNamedPipeW

    def absent():
        return not wait(name, 1) and ctypes.get_last_error() == 2

    if not absent():
        raise RuntimeError(
            "An existing daemon is running, skipped to protect its sessions"
        )
    with (
        tempfile.TemporaryDirectory(prefix="HTunnel 自动启动 ") as raw,
        bind(address="127.0.0.2") as tcp,
        bind(True, "127.0.0.2") as udp,
    ):
        tmp = Path(raw)
        env = dict(os.environ, USERPROFILE=raw, HOME=raw)
        cli = tmp / CLI.name
        if package:
            with zipfile.ZipFile(ROOT / "release/cli/HTunnel-CLI-Windows-x64.zip") as z:
                assert sorted(z.namelist()) == [
                    "README.md",
                    "htunnel.exe",
                    "htunneld.exe",
                ]
                z.extractall(tmp)
        else:
            for f in (CLI, HOST):
                shutil.copy(f, tmp)
        tcp.listen()
        for sock, fn in [(tcp, tcp_echo), (udp, udp_echo)]:
            threading.Thread(target=fn, args=(sock,), daemon=True).start()

        def server(*args):
            return sp.run(
                [SERVER, *args], cwd=tmp, check=True, capture_output=True, timeout=8
            ).stdout.strip()

        def call(*args, data=b""):
            r = sp.run(
                [cli, *args],
                cwd=tmp,
                env=env,
                input=data,
                capture_output=True,
                timeout=20,
            )
            if r.returncode:
                raise RuntimeError((args[0], r.stderr[:150]))
            return json.loads(r.stdout)

        server("init")
        hs = choose()
        cfg = tmp / "config.yaml"
        cfg.write_text(
            cfg.read_text(encoding="utf8")
            .replace(":22222", f":{hs}")
            .replace("127.0.0.1:25565", f"127.0.0.2:{tcp.getsockname()[1]}")
            .replace("127.0.0.1:24454", f"127.0.0.2:{udp.getsockname()[1]}")
            .replace("policy: fixed", "policy: dynamic")
            .replace("policy: preferred", "policy: dynamic"),
            encoding="utf8",
        )
        server("group-create", "--name", "test", "--apps", "mc-main,voice")
        with process([SERVER, "serve"], tmp):
            try:
                with cf.ThreadPoolExecutor(2) as pool:
                    a, b = pool.map(call, ["status", "status"])
                assert a["daemonId"] == b["daemonId"] and not a["leases"]
                reject_anonymous(name)
                bad = sp.run(
                    [CLI, "status"], env=env, cwd=tmp, capture_output=True, timeout=10
                )
                assert bad.returncode and b"untrusted pipe process image" in bad.stderr
                print(
                    "PASS simultaneous CLI startup, single instance, rejected different install path"
                )
                token = server(
                    "group-export",
                    "--name",
                    "test",
                    "--host",
                    "localhost",
                    "--port",
                    str(hs),
                )
                assert (
                    call("import", "smoke", data=token + b"\n")["profileId"]
                    == "smoke"
                )
                assert (tmp / ".htunnel/profiles/smoke/profile.json").is_file()
                assert call("list")["profiles"] == ["smoke"]
                with sp.Popen(
                    [cli, "start", "smoke", "mc-main", "voice"],
                    env=env,
                    cwd=tmp,
                    stdin=sp.PIPE,
                    stdout=sp.PIPE,
                    stderr=sp.PIPE,
                ) as p:
                    try:

                        def ready():
                            assert p.poll() is None
                            st = call("status")
                            endpoints = st["tunnel"]["endpoints"]
                            if len(endpoints) == 2 and all(
                                x["state"] == "ready" for x in endpoints
                            ):
                                return {x["id"]: x["port"] for x in endpoints}

                        ports = until(ready, 12)
                        with (
                            socket.create_connection(
                                (ADDR, ports["mc-main"]), timeout=4
                            ) as s,
                            bind(True) as u,
                        ):
                            s.sendall(b"game")
                            assert s.recv(4) == b"game"
                            u.settimeout(4)
                            u.sendto(b"voice", (ADDR, ports["voice"]))
                            assert u.recv(5) == b"voice"
                        time.sleep(0.4)
                        assert call("stop-all", "--confirm")["stopped"]
                        stdout, stderr = p.communicate(timeout=6)
                        assert b"READY" in stdout and b"STOPPED" in stderr
                        assert not call("status")["leases"]
                        print(
                            "PASS import, list, start, TCP and UDP echo, explicit stop"
                        )
                    finally:
                        stop(p)
            finally:
                until(absent, 45)
                time.sleep(0.25)
            print("PASS automatic idle exit")


if __name__ == "__main__":
    check("--package" in sys.argv)
