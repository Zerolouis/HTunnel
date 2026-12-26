"""Exercise the packaged dialog without touching player profiles."""

import os
import secrets
import socket
import subprocess as sp
import tempfile
from pathlib import Path

root = Path(__file__).resolve().parents[2]
server = root / "dist/server/tunnelsrv.exe"
jar = root / "dist/hmcl/HMCL-HTunnel.jar"
deps = root / ".tools/gradle-home/caches/modules-2/files-2.1/org.openjfx"
modules = os.pathsep.join(str(p) for p in deps.rglob("*-win.jar"))
args = ["--module-path", modules, "--add-modules", "javafx.controls"]
out = root / ".tools/window-test"
out.mkdir(exist_ok=True)
(root / "dist/results").mkdir(exist_ok=True, parents=True)
sp.run(["javac", *args, "-d", out, root / "tests/WindowSmoke.java"], check=True)
with tempfile.TemporaryDirectory() as tmp:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        port = s.getsockname()[1]
    sp.run([server, "init"], cwd=tmp, check=True)
    path = Path(tmp) / "config.yaml"
    path.write_text(
        path.read_text(encoding="utf8").replace(":22222", ":" + str(port)),
        encoding="utf8",
    )
    sp.run(
        [server, "group-create", "--name", "test", "--apps", "mc-main,voice"],
        cwd=tmp,
        check=True,
    )
    token = sp.run(
        [
            server,
            "group-export",
            "--format",
            "v1",
            "--name",
            "test",
            "--port",
            str(port),
        ],
        cwd=tmp,
        capture_output=True,
        check=True,
    ).stdout.strip()
    srv = sp.Popen([server, "serve"], cwd=tmp, stdout=sp.PIPE)
    try:
        assert srv.stdout.readline().startswith(b"READY")
        sp.run(
            [
                "java",
                *args,
                "--enable-native-access=javafx.graphics",
                "-Dprism.order=sw",
                "-Duser.home=" + tmp,
                "-cp",
                str(out) + os.pathsep + str(jar),
                "WindowSmoke",
                root / "dist/results/htunnel-dialog.png",
            ],
            input=token + b"\n" + secrets.token_hex(16).encode() + b"\n",
            cwd=tmp,
            check=True,
            timeout=40,
        )
    finally:
        srv.kill()
        srv.wait()
