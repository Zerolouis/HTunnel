"""Combine the Flutter client and launcher only if they use an identical daemon."""

import hashlib
import zipfile
from pathlib import Path

from archives import ROOT, sums

OUT = ROOT / "release/windows"
FLUTTER = ROOT / "release/flutter/HTunnel-Flutter-Windows-x64.zip"
LAUNCHER = ROOT / "release/hmcl/HMCL-HTunnel.exe"
SOURCE = LAUNCHER.with_name("HMCL-HTunnel-source.zip")
GUIDE = ROOT / "server/deploy/玩家联测.md"


def build():
    with zipfile.ZipFile(FLUTTER) as ui, zipfile.ZipFile(LAUNCHER) as hmcl:
        daemon = ui.read("htunneld.exe")
        if (
            daemon != hmcl.read("assets/htunnel/htunneld.exe")
            or hashlib.sha256(daemon).hexdigest()
            != hmcl.read("assets/htunnel/htunneld.sha256").decode().strip()
        ):
            raise ValueError("Rebuild Flutter and HMCL with the same daemon")
    files = [FLUTTER, LAUNCHER, SOURCE, GUIDE]
    for path in files[:-1]:
        manifest = path.parent / "SHA256SUMS"
        hashes = {
            line.split()[1]: line.split()[0]
            for line in manifest.read_text().splitlines()
        }
        if hashes.get(path.name) != hashlib.sha256(path.read_bytes()).hexdigest():
            raise ValueError(f"Package digest mismatch: {path.name}")
        with zipfile.ZipFile(path) as bundle:
            if bundle.testzip() or any(
                Path(name).name
                in {
                    ".env",
                    "admin.token",
                    "profile.json",
                    "state.db",
                    "config.yaml",
                    "device.dpapi",
                    "device.key",
                    "host_ed25519.key",
                }
                for name in bundle.namelist()
            ):
                raise ValueError(f"Invalid package: {path.name}")
    OUT.mkdir(parents=True, exist_ok=True)
    archive = OUT / "HTunnel-Windows.zip"
    stage = archive.with_suffix(".tmp")
    with zipfile.ZipFile(stage, "w") as z:
        for path in files:
            z.write(path, path.name)
    with zipfile.ZipFile(stage) as z:
        if z.testzip() or set(z.namelist()) != {p.name for p in files}:
            raise ValueError("Invalid kit")
    stage.replace(archive)
    sums(OUT, [archive])
    print(archive.name, archive.stat().st_size)


if __name__ == "__main__":
    build()
