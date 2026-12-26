"""Check Windows daemon sharing and deletion of profiles shared with HMCL."""

import json
import os
import secrets
import subprocess as sp
import tempfile
from pathlib import Path
from shutil import copy2

from e2e import ROOT
from r1 import process


def check():
    with tempfile.TemporaryDirectory() as raw:
        tmp = Path(raw)
        name = "HTunnel-ui-smoke-" + secrets.token_hex(10) + "-"
        pipe = ROOT / "client/internal/ipc/pipe_windows.go"
        alt = tmp / "pipe_windows.go"
        alt.write_text(
            pipe.read_text(encoding="utf8").replace("HTunnel-v1-", name),
            encoding="utf8",
        )
        overlay = tmp / "overlay.json"
        overlay.write_text(json.dumps({"Replace": {str(pipe): str(alt)}}))
        daemon = tmp / "hmcl/htunneld.exe"
        bridge = tmp / "ui/htunnel-ui.exe"
        for path in [daemon, bridge]:
            sp.run(
                [
                    "go",
                    "-C",
                    ROOT / "client",
                    "build",
                    "-trimpath",
                    f"-overlay={overlay}",
                    "-o",
                    path,
                    "./cmd/" + path.stem,
                ],
                check=True,
            )
        companion = bridge.with_name("htunneld.exe")

        def query(method="profile.list", **params):
            result = sp.run(
                [bridge],
                input=json.dumps({"method": method, "params": params}).encode() + b"\n",
                cwd=bridge.parent,
                env=dict(os.environ, USERPROFILE=raw),
                capture_output=True,
                timeout=8,
                check=True,
            )
            return json.loads(result.stdout)

        with process([daemon, "run", "--profiles", tmp / "profiles"], tmp):
            copy2(daemon, companion)
            assert query()["result"]["profiles"] == []
            sample = tmp / "profiles" / "Demo"
            sample.mkdir(parents=True)
            (sample / "profile.json").write_text("{}")
            (sample / "device.dpapi").write_bytes(b"test")
            instance = sample / "instance.txt"
            instance.write_text("测试实例", encoding="utf8")
            assert (
                query("profile.delete", profileId="Demo")["error"] == "CONFIRM_REQUIRED"
            )
            extra = sample / "notes.txt"
            extra.write_text("keep")
            assert (
                query("profile.delete", profileId="Demo", confirm=True)["error"]
                == "PROFILE_EXTRA_FILES"
            )
            assert extra.read_text() == "keep" and instance.exists()
            extra.unlink()
            instance.unlink()
            instance.mkdir()
            assert (
                query("profile.delete", profileId="Demo", confirm=True)["error"]
                == "PROFILE_IO"
            )
            assert instance.is_dir() and (sample / "device.dpapi").is_file()
            instance.rmdir()
            instance.write_text("测试实例", encoding="utf8")
            assert query("profile.delete", profileId="Demo", confirm=True)["result"][
                "deleted"
            ]
            assert not sample.exists()
            assert query()["result"]["profiles"] == []
            copy2(bridge, companion)
            assert query() == {"error": "UNTRUSTED"}
        print("PASS HMCL profile deletion, unknown file protection and daemon identity")


if __name__ == "__main__":
    check()
