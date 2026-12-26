import hashlib
import shutil
from pathlib import Path
from subprocess import run

root = Path(__file__).resolve().parents[2]
out = root / "dist"
out.mkdir(exist_ok=True)
lib = out / "lib"
lib.mkdir(exist_ok=True)
jars = sorted((root / ".tools").glob("*.jar"))
if len(jars) != 5:
    raise SystemExit("Expected 5 dependencies from tests/legacy/deps.py")
for f in jars:
    shutil.copyfile(f, lib / f.name)
manifest = root / ".tools/manifest.txt"
manifest.write_text(
    "Manifest-Version: 1.0\nMain-Class: TunnelCli\nClass-Path: "
    + " ".join("lib/" + f.name for f in jars)
    + "\n\n",
    encoding="ascii",
)
run(
    [
        "javac",
        "--release",
        "17",
        "-cp",
        ".tools/*",
        "-d",
        ".tools",
        "tests/legacy/java/TunnelCli.java",
    ],
    check=True,
    cwd=root,
)
run(
    [
        "jar",
        "--create",
        "--file",
        "dist/tunnel-cli.jar",
        "--manifest",
        str(manifest),
        "-C",
        ".tools",
        "TunnelCli.class",
    ],
    check=True,
    cwd=root,
)
p = run(["java", "-jar", "dist/tunnel-cli.jar"], capture_output=True, cwd=root)
assert b"host port user clientPrivateKey" in p.stderr
checks = [
    hashlib.sha256(f.read_bytes()).hexdigest() + "  " + f.relative_to(out).as_posix()
    for f in sorted(out.rglob("*"))
    if f.is_file() and f.name != "SHA256SUMS"
]
(out / "SHA256SUMS").write_text("\n".join(checks) + "\n", encoding="ascii")
