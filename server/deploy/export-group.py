"""Export a public R5 group configuration. Refuse non-public DNS or a mismatched target."""

import argparse
import base64
import ipaddress
import re
import socket
import subprocess
import sys
from urllib.parse import parse_qs, urlsplit


def check_host(host, port):
    if not host or not 1 <= port <= 65535:
        raise ValueError("Invalid public endpoint")
    answers = socket.getaddrinfo(host, port, socket.AF_INET, socket.SOCK_STREAM)
    if not answers or any(
        not ipaddress.IPv4Address(answer[4][0]).is_global for answer in answers
    ):
        raise ValueError("Refusing non-public IPv4 address")


def check_export(link, host, port):
    if not link.startswith("htunnel://v2/"):
        raise ValueError("Invalid link format")
    payload = link.removeprefix("htunnel://v2/")
    url = urlsplit(
        base64.urlsafe_b64decode(payload + "=" * (-len(payload) % 4)).decode("ascii")
    )
    q = parse_qs(url.query, strict_parsing=True)
    if (
        url.scheme != "htunnel"
        or url.netloc != "v1"
        or url.path
        or url.fragment
        or q.get("h") != [host]
        or q.get("p") != [str(port)]
        or set(q) != {"h", "p", "i", "fp"}
        or any(
            len(q[k]) != 1 or not re.fullmatch(r"[a-zA-Z0-9_-]{43}", q[k][0])
            for k in ["i", "fp"]
        )
    ):
        raise ValueError("Invalid group endpoint or parameters")


def export(host, port, name):
    check_host(host, port)
    cmd = [
        "./tunnelsrv",
        "group-export",
        "--host",
        host,
        "--port",
        str(port),
        "--name",
        name,
    ]
    proc = subprocess.run(cmd, timeout=8, capture_output=True, check=True, text=True)
    link = proc.stdout.strip()
    check_export(link, host, port)
    print(link, flush=True)


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("--host", required=True)
    p.add_argument("--port", required=True, type=int)
    p.add_argument("--name", required=True)
    args = p.parse_args()
    if sys.stdout.isatty():
        p.error("Write stdout to a private file or management pipe")
    export(args.host, args.port, args.name)
