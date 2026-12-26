"""Local Windows preview and source bundle. No user profiles or lab configuration."""

import hashlib
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]

out = ROOT / "release/cli"
out.mkdir(parents=True, exist_ok=True)


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def package(name, files):
    path = out / name
    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as z:
        for src, arc in files:
            assert src.resolve().is_relative_to(ROOT) and src.is_file()
            assert src.suffix in {
                ".exe",
                ".md",
                ".mod",
                ".sum",
                ".go",
                ".py",
                ".ps1",
                ".jsonl",
                ".txt",
            }
            z.write(src, arc)
    with zipfile.ZipFile(path) as z:
        assert z.testzip() is None and len(set(z.namelist())) == len(files)
        for src, arc in files:
            assert z.read(arc) == src.read_bytes()
    print(name, len(files), "files verified")
    return path


if __name__ == "__main__":
    cli = package(
        "HTunnel-CLI-Windows-x64.zip",
        [
            (ROOT / "dist/cli/htunnel.exe", "htunnel.exe"),
            (ROOT / "dist/cli/htunneld.exe", "htunneld.exe"),
            (ROOT / "client/README.md", "README.md"),
        ],
    )
    paths = [
        ROOT / "client/go.mod",
        ROOT / "client/go.sum",
        ROOT / "client/README.md",
        ROOT / "docs/protocol/IPC_V1.md",
        ROOT / "scripts/build_cli.ps1",
        ROOT / "scripts/package_cli.py",
        *sorted((ROOT / "client/cmd").rglob("*.go")),
        *sorted((ROOT / "client/internal").rglob("*.go")),
        *(
            ROOT / "tests" / name
            for name in [
                "e2e.py",
                "r1.py",
                "r3.py",
                "r3_auto.py",
            ]
        ),
    ]
    source = package(
        "HTunnel-CLI-source.zip", [(p, p.relative_to(ROOT).as_posix()) for p in paths]
    )
    (out / "SHA256SUMS").write_text(
        "".join(f"{digest(p)}  {p.name}\n" for p in [cli, source]), encoding="ascii"
    )
