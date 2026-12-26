"""Smoke-test the packaged HMCL integration using disposable loopback services."""

import contextlib
import ctypes
import os
import re
import shutil
import subprocess as sp
import tempfile
import threading
import zipfile
from pathlib import Path

from e2e import ROOT, SERVER, bind, choose, tcp_echo, udp_echo
from r1 import process
from r3 import until

DIST = ROOT / "dist/hmcl"
IMAGES = DIST / "screens"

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


def exercise():
    IMAGES.mkdir(parents=True, exist_ok=True)
    if not absent():
        raise RuntimeError("Another daemon is active, refused to touch its sessions")
    with (
        tempfile.TemporaryDirectory(prefix="HTunnel HMCL 联测 ") as raw,
        contextlib.ExitStack() as stack,
    ):
        tmp = Path(raw)
        env = dict(os.environ, USERPROFILE=raw, HOME=raw, LOCALAPPDATA=raw)
        launcher = tmp / "启动器"
        launcher.mkdir()
        shutil.copy(ROOT / "release/hmcl/HMCL-HTunnel.exe", launcher)
        tcp = stack.enter_context(bind(address="127.0.0.2"))
        udp = stack.enter_context(bind(True, "127.0.0.2"))
        tcp.listen()
        for sock, fn in [(tcp, tcp_echo), (udp, udp_echo)]:
            threading.Thread(target=fn, args=(sock,), daemon=True).start()

        def ctl(*args):
            return sp.run(
                [SERVER, *args], cwd=tmp, capture_output=True, check=True, timeout=8
            ).stdout.strip()

        ctl("init")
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
        ctl("group-create", "--name", "test", "--apps", "mc-main,voice")
        stack.enter_context(process([SERVER, "serve"], tmp))

        def invite():
            return ctl(
                "group-export",
                "--name",
                "test",
                "--host",
                "localhost",
                "--port",
                str(hs),
            )

        deps = ROOT / ".tools/gradle-home/caches/modules-2/files-2.1/org.openjfx"
        mods = os.pathsep.join(str(p) for p in deps.rglob("*-win.jar"))
        args = ["--module-path", mods, "--add-modules", "javafx.controls"]
        jar = launcher / "HMCL-HTunnel.exe"
        with zipfile.ZipFile(jar) as z:
            manifest = z.read("META-INF/MANIFEST.MF").decode().replace("\r\n ", "")
            opens = next(
                line for line in manifest.splitlines() if line.startswith("Add-Opens: ")
            )
            assert "assets/htunnel.css" not in z.namelist()
        sp.run(
            ["javac", *args, "-cp", jar, "-d", tmp, ROOT / "tests/WindowSmoke.java"],
            check=True,
        )

        def java(data, handoff):
            cmd = [
                "java",
                *args,
                *["--add-opens=" + key + "=ALL-UNNAMED" for key in opens.split()[1:]],
                "--enable-native-access=javafx.graphics,ALL-UNNAMED",
                "-Dprism.order=sw",
                "-Duser.home=" + raw,
                "-cp",
                raw + os.pathsep + str(jar),
                "WindowSmoke",
                IMAGES / ("hmcl.png" if handoff else "solo.png"),
            ]
            sp.run(
                cmd + (["--handoff"] if handoff else []),
                input=data,
                env=env,
                cwd=tmp,
                check=True,
                timeout=40,
            )

        try:
            java(invite() + b"\n", False)
        finally:
            until(absent, 48)
        (cached,) = (tmp / "HTunnel/bin").glob("*/htunneld.exe")
        with zipfile.ZipFile(jar) as archive:
            assert cached.read_bytes() == archive.read("assets/htunnel/htunneld.exe")
        print("PASS HMCL registration, disconnect and automatic daemon exit")


if __name__ == "__main__":
    exercise()
