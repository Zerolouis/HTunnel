"""Reject private files and scan staged changes or all local Git refs."""
import argparse
import re
import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
BLOCKED = re.compile(
    r"(?i)(?:^|/)(?:\.env(?:\..+)?|config\.yaml(?:\.bak)?|state\.db(?:-.*)?|"
    r"device_ed25519|profile\.json|id_rsa|id_ed25519|"
    r"[^/]*\.(?:htunnel|token|dpapi|key|pem|pfx|p12|jks|ppk|log|db|jsonl|xdb|zip))$"
    r"|(?:^|/)(?:\.htunnel|\.tools|release|dist|docs/history)/"
)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--staged", action="store_true")
    staged = parser.parse_args().staged
    names = ["diff", "--cached", "--name-only", "--diff-filter=ACMRT"] if staged else ["ls-files"]
    files = subprocess.check_output(["git", *names, "-z"], cwd=ROOT)
    for raw in files.split(b"\0"):
        path = raw.decode("utf-8")
        if BLOCKED.search(path) and Path(path).name != ".env.example":
            raise SystemExit("Refusing to publish a private file or build artifact. Check the Git index.")
    opts = ["--pre-commit", "--staged"] if staged else ["--log-opts=--all -m"]
    local = subprocess.run(
        ["git", "config", "--local", "--get", "htunnel.gitleaks"],
        cwd=ROOT, capture_output=True, text=True, check=False,
    )
    executable = local.stdout.strip() or "gitleaks"
    try:
        return subprocess.call(
            [executable, "git", "--config", ".gitleaks.toml", "--redact=100", "--no-banner", *opts, "."],
            cwd=ROOT,
        )
    except FileNotFoundError:
        raise SystemExit("Install Gitleaks 8.24.3 or later and add it to PATH.") from None


if __name__ == "__main__":
    raise SystemExit(main())
