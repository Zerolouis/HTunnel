"""Verify the self-contained HMCL launcher and package its corresponding sources."""

import hashlib
import shutil
import subprocess as sp
import zipfile

from archives import ROOT, add, make, sums

OUT = ROOT / "release/hmcl"
OUT.mkdir(parents=True, exist_ok=True)
folder = ROOT / "dist/hmcl"
launcher = OUT / "HMCL-HTunnel.exe"
source = OUT / "HMCL-HTunnel-source.zip"
archives = [launcher, source]

with zipfile.ZipFile(folder / "HMCL-HTunnel.jar") as jar:
    assert (
        "htunnel/Pipe.class" in jar.namelist()
        and "htunnel/Tunnel.class" in jar.namelist()
    )
    assert (
        "htunnel/Transport.class" not in jar.namelist()
        and "htunnel/Cli.class" not in jar.namelist()
    )
    assert b"sshd-" not in jar.read("META-INF/MANIFEST.MF")
    core = (folder / "htunneld.exe").read_bytes()
    assert jar.read("assets/htunnel/htunneld.exe") == core
    assert (
        jar.read("assets/htunnel/htunneld.sha256").decode().strip()
        == hashlib.sha256(core).hexdigest()
    )
    assert (
        jar.read("assets/htunnel/licenses/HMCL.txt")
        == (ROOT / "HMCL/LICENSE").read_bytes()
    )
    stub = jar.read("assets/HMCLauncher.exe")
    assert stub.startswith(b"MZ")
    assert (folder / launcher.name).read_bytes() == stub + (
        folder / "HMCL-HTunnel.jar"
    ).read_bytes()
shutil.copyfile(folder / launcher.name, launcher)

with make(source) as z:
    for pattern in [
        "client/go.mod",
        "client/go.sum",
        "client/**/*.go",
        "docs/protocol/IPC_V1.md",
        "scripts/build_hmcl.ps1",
        "scripts/package_hmcl.py",
        "scripts/archives.py",
        "docs/HMCL.md",
    ]:
        for f in sorted(ROOT.glob(pattern)):
            add(z, f, f.relative_to(ROOT).as_posix())
    tree = ROOT / "HMCL"
    if (tree / ".git").exists():
        files = set(
            sp.check_output(["git", "ls-files", "-z"], cwd=tree)
            .decode()
            .strip("\0")
            .split("\0")
        )
        files.update(
            [
                "HMCL/src/main/java/org/jackhuang/hmcl/ui/main/TunnelPage.java",
                "HMCLTunnel/build.gradle.kts",
            ]
        )
        files.update(
            p.relative_to(tree).as_posix()
            for p in (tree / "HMCLTunnel/src").rglob("*.java")
        )
    else:
        files = set((ROOT / "hmcl-sources.txt").read_text(encoding="utf8").splitlines())
    z.writestr("hmcl-sources.txt", "\n".join(sorted(files)) + "\n")
    for name in sorted(files):
        add(z, tree / name, "HMCL/" + name)
for path in archives:
    with zipfile.ZipFile(path) as z:
        assert z.testzip() is None and len(z.namelist()) == len(set(z.namelist()))
        print(path.name, path.stat().st_size, len(z.namelist()), "verified")
sums(OUT, archives)
