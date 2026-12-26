"""Package only release artifacts. Verify the Go control layer is actually present."""

import hashlib
import os
import shutil
import subprocess as sp
import sys
import zipfile
from pathlib import Path

root = Path(__file__).resolve().parent.parent
out = root / "release/flutter"
out.mkdir(parents=True, exist_ok=True)
base = root / "flutter_client/build"


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def windows():
    version = next(
        line.split()[1].split("+")[0]
        for line in (root / "flutter_client/pubspec.yaml")
        .read_text(encoding="utf8")
        .splitlines()
        if line.startswith("version:")
    )
    folder = out / f"HTunnel-Flutter-Windows-x64-{version}"
    runner = base / "windows/x64/runner/Release"
    daemon = root / "dist/flutter/htunneld.exe"
    assert (runner / "data/app.so").stat().st_size > 1_000_000
    archive = out / "HTunnel-Flutter-Windows-x64.zip"
    with zipfile.ZipFile(archive.with_suffix(".tmp"), "w", zipfile.ZIP_DEFLATED) as z:
        for f in sorted(runner.rglob("*")):
            if f.is_file() and f.suffix not in [".pdb", ".ilk", ".lib", ".exp"]:
                z.write(f, f.relative_to(runner).as_posix())
        z.write(root / "dist/flutter/htunnel-ui.exe", "htunnel-ui.exe")
        z.write(daemon, "htunneld.exe")
        z.write(root / "flutter_client/README.md", "README.md")
        goroot = Path(sp.check_output(["go", "env", "GOROOT"], text=True).strip())
        z.write(goroot / "LICENSE", "licenses/Go.txt")
        dirs = sp.check_output(
            [
                "go",
                "-C",
                str(root / "client"),
                "list",
                "-m",
                "-f",
                "{{.Dir}}",
                "github.com/Microsoft/go-winio",
                "golang.org/x/sys",
                "golang.org/x/crypto",
            ],
            text=True,
        ).splitlines()
        for d in map(Path, dirs):
            z.write(d / "LICENSE", "licenses/" + d.name + ".txt")
    with zipfile.ZipFile(archive.with_suffix(".tmp")) as z:
        assert not z.testzip() and {
            "htunnel.exe",
            "htunneld.exe",
            "htunnel-ui.exe",
            "data/app.so",
        } <= set(z.namelist())
        assert not any(
            Path(n).suffix.lower() in {".htunnel", ".token", ".dpapi", ".key", ".pem", ".pfx", ".db", ".p12", ".jks", ".log"}
            or Path(n).name.lower() in {"profile.json", ".env", "config.yaml"}
            or Path(n).name.lower().startswith(".env.")
            for n in z.namelist()
        )
        # An older build with the same version can still be open in the tray.
        if folder.exists():
            folder = folder.with_name(
                folder.name + "-" + digest(archive.with_suffix(".tmp"))[:10]
            )
        if not folder.exists():
            z.extractall(folder)
        if not all(
            (folder / name).read_bytes() == z.read(name) for name in z.namelist()
        ):
            raise ValueError("Extracted files differ from Windows package")
        print("Windows executable:", folder / "htunnel.exe")
    archive.with_suffix(".tmp").replace(archive)
    print(archive.name, archive.stat().st_size, digest(archive))


def android():
    tools = Path(os.environ["ANDROID_HOME"]) / "build-tools/36.0.0"
    for abi in ["arm64-v8a", "armeabi-v7a", "x86_64"]:
        file = base / f"app/outputs/flutter-apk/app-{abi}-release.apk"
        sp.run([tools / "apksigner.bat", "verify", file], check=True)
        with zipfile.ZipFile(file) as z:
            assert not z.testzip()
            assert {
                f"lib/{abi}/lib{x}.so" for x in ["app", "flutter", "htunnel"]
            } <= set(z.namelist())
            assert z.read(f"lib/{abi}/libhtunnel.so").find(b"HTRequest") >= 0
        dest = out / f"HTunnel-Android-{abi}.apk"
        shutil.copy2(file, dest)
        print(dest.name, dest.stat().st_size, digest(dest))


def checksums():
    paths = sorted(out.glob("HTunnel-*"))
    (out / "SHA256SUMS").write_text(
        "".join(
            f"{digest(p)}  {p.name}\n"
            for p in paths
            if p.is_file() and p.suffix in {".zip", ".apk", ".gz"}
        ),
        encoding="ascii",
    )


if __name__ == "__main__":
    if "--android" in sys.argv:
        android()
    else:
        windows()
    checksums()
