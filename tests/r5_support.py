"""Reusable private-LAN fixtures. No machine paths, keys or environment files in the project."""

import argparse
import contextlib
import hashlib
import ipaddress
import json
import re
import shlex
import subprocess as sp
from dataclasses import dataclass

from e2e import ROOT


@dataclass(frozen=True)
class Lab:
    host: str
    user: str

    def __post_init__(self):
        ip = ipaddress.IPv4Address(self.host)
        if not any(
            ip in ipaddress.ip_network(net)
            for net in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")
        ):
            raise ValueError("Select a private LAN host")
        if not re.fullmatch("[A-Za-z_][A-Za-z0-9_.-]{0,63}", self.user):
            raise ValueError("Use a local SSH username")

    @staticmethod
    def parse():
        parser = argparse.ArgumentParser()
        parser.add_argument(
            "--host", required=True, help="Ubuntu LAN IPv4 address, same /24"
        )
        parser.add_argument(
            "--user", required=True, help="SSH username, key authentication"
        )
        return Lab(**vars(parser.parse_args()))

    @contextlib.contextmanager
    def fixture(self, budget=None, seconds=30, soak=0):
        if not __debug__:
            raise RuntimeError("Assertions must be enabled")
        if (
            budget not in (None, 12, 32)
            or seconds not in (2, 30)
            or soak not in (0, 15, 1800)
            or (soak and budget != 12)
        ):
            raise ValueError("Invalid benchmark settings")
        server = ROOT / "dist/server/tunnelsrv-linux-amd64"
        payload = server.read_bytes()
        fixture = "r1_fixture.py" if budget is None else "r3_fixture.py"
        code = (ROOT / "tests" / fixture).read_text(encoding="utf8")
        args = [
            "python3",
            "-u",
            "-c",
            code,
            self.host,
            str(budget or seconds),
            str(len(payload)),
            hashlib.sha256(payload).hexdigest(),
        ]
        if soak:
            args.extend(["soak", str(soak)])
        elif budget is not None:
            args.append("compare")
        ssh = [
            "ssh",
            "-T",
            "-oBatchMode=yes",
            "-oStrictHostKeyChecking=yes",
            "-oConnectTimeout=6",
            self.user + "@" + self.host,
        ]
        p = sp.Popen([*ssh, shlex.join(args)], stdin=sp.PIPE, stdout=sp.PIPE)
        ports = []
        try:
            p.stdin.write(payload)
            p.stdin.flush()
            secret = p.stdout.readline().strip()
            if not secret.startswith(b"htunnel://v1?"):
                raise RuntimeError("Temporary fixture not ready")
            ports.append(int(secret.split(b"&p=")[1].split(b"&")[0]))
            if budget is None or soak:
                yield secret
            else:
                direct = json.loads(p.stdout.readline())
                if set(direct) != {"mc-main", "voice", "pack"} or not all(
                    type(v) is int and 0 < v < 65536 for v in direct.values()
                ):
                    raise RuntimeError("Bad direct endpoints")
                ports.extend(direct.values())
                yield secret, direct
        finally:
            p.stdin.close()
            p.stdout.close()
            try:
                p.wait(15)
            except sp.TimeoutExpired:
                p.terminate()
                p.wait(5)
                raise
            if p.returncode or not ports:
                raise RuntimeError("Temporary fixture exited with an error")
            filters = " or ".join(f"sport = :{v}" for v in ports)
            if sp.check_output(
                [*ssh, f"ss -Hltnu '( {filters} )'"], timeout=12
            ).strip():
                raise RuntimeError("Temporary listener still active")
            print("PASS temporary listeners released", flush=True)
