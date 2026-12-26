import hashlib
import subprocess as sp
from pathlib import Path

root = Path(__file__).resolve().parents[2]
out = root / "dist/v1"
out.mkdir(parents=True, exist_ok=True)
deps = sorted((root / "dist/lib").glob("*.jar"))
assert len(deps) == 5
gson = out / "gson-2.15.0.jar"
if not gson.exists():
    sp.run(
        [
            "curl.exe",
            "-fsSL",
            "--max-time",
            "40",
            "https://repo.maven.apache.org/maven2/com/google/code/gson/gson/2.15.0/"
            + gson.name,
            "-o",
            gson,
        ],
        check=True,
    )
if (
    hashlib.sha256(gson.read_bytes()).hexdigest()
    != "96d3dd843dc2911de01cdabcd50064cb9e860353102a0a78c96fd833d396fc7d"
):
    raise ValueError("gson checksum")
manifest = root / ".tools/V1.MF"
manifest.write_text(
    "Manifest-Version: 1.0\nMain-Class: htunnel.Cli\nClass-Path: "
    + gson.name
    + " "
    + " ".join("../lib/" + p.name for p in deps)
    + "\n\n",
    encoding="ascii",
)
classes = root / ".tools/v1classes"
sp.run(
    [
        "javac",
        "--release",
        "17",
        "-encoding",
        "UTF-8",
        "-cp",
        "dist/lib/*;dist/v1/gson-2.15.0.jar",
        "-d",
        classes,
        *sorted((root / "tests/legacy/java/v1").glob("*.java")),
    ],
    check=True,
    cwd=root,
)
sp.run(
    [
        "jar",
        "--create",
        "--file",
        out / "htunnel.jar",
        "--manifest",
        manifest,
        "-C",
        classes,
        "htunnel",
    ],
    check=True,
    cwd=root,
)
