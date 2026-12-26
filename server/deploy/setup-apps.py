"""Configure a fresh R5 instance. Only replace the installer's empty policy."""

import argparse
import ipaddress
import os
import subprocess
import tempfile
from pathlib import Path

import yaml


def endpoint(value):
    ip, port = value.split(":")
    if not ipaddress.IPv4Address(ip).is_private or not 1 <= int(port) <= 65535:
        raise ValueError("Expected a private IPv4 endpoint")
    return value


def setup(mc, ts):
    cfg = Path("config.yaml")
    old = cfg.read_bytes()
    doc = yaml.safe_load(old)
    if doc["groups"] != [] or doc["services"] != []:
        raise SystemExit("Refusing to overwrite existing policy")
    doc["services"] = [
        {
            "id": "mc-main",
            "name": "Minecraft",
            "kind": "minecraft",
            "protocol": "tcp",
            "target": mc,
            "default_local_port": 25565,
            "lane": "game",
            "port_policy": "preferred",
        },
        {
            "id": "ts-voice",
            "name": "TeamSpeak",
            "kind": "generic",
            "protocol": "udp",
            "target": ts,
            "default_local_port": 9987,
            "lane": "voice",
            "port_policy": "preferred",
        },
    ]
    if doc["listen"] in (mc, ts):
        raise ValueError("Backend conflicts with listener")
    with tempfile.TemporaryDirectory(dir=".") as tmp:
        staged = Path(tmp) / "config.yaml"
        staged.write_text(yaml.safe_dump(doc, sort_keys=False), encoding="utf8")
        staged.chmod(0o600)
        # Validate with the deployed server parser in a private temporary directory.
        subprocess.run(
            [Path("tunnelsrv").resolve(), "devices"],
            cwd=tmp,
            check=True,
            capture_output=True,
            timeout=5,
        )
        if cfg.read_bytes() != old:
            raise RuntimeError("Policy changed during setup")
        with Path("empty-policy.yaml").open("xb") as f:
            f.write(old)
        os.replace(staged, cfg)
    print(
        "Configured",
        "Minecraft TCP and TeamSpeak UDP. Assign apps to groups in the admin panel.",
    )


if __name__ == "__main__":
    os.umask(0o077)
    args = argparse.ArgumentParser()
    args.add_argument("--minecraft", required=True, type=endpoint)
    args.add_argument("--teamspeak", required=True, type=endpoint)
    config = args.parse_args()
    setup(config.minecraft, config.teamspeak)
