"""Allowlisted source archives for the optional launcher distribution."""

import hashlib
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def add(z, p, arc):
    assert p.is_file() and not p.is_symlink() and p.resolve().is_relative_to(ROOT)
    assert p.name not in {
        ".env",
        "config.yaml",
        "state.db",
        "profile.json",
    } and p.suffix.lower() not in {".htunnel", ".token", ".dpapi", ".key", ".p12", ".pfx", ".jks"}
    assert not any(
        s in Path(arc).parts for s in ["..", ".git", ".tools", ".venv", "__pycache__"]
    )
    if p.suffix.lower() == ".pem":
        assert (
            "HMCLCore/src/test/resources/" in arc
            and b"PRIVATE KEY" not in p.read_bytes()
        )
    z.write(p, arc)


def make(path):
    return zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED, compresslevel=6)


def sums(root, files):
    (root / "SHA256SUMS").write_text(
        "".join(
            hashlib.sha256(p.read_bytes()).hexdigest()
            + "  "
            + p.relative_to(root).as_posix()
            + "\n"
            for p in sorted(files)
            if p.is_file() and p.name != "SHA256SUMS"
        ),
        encoding="ascii",
        newline="\n",
    )
