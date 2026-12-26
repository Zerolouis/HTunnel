"""Private LAN-only game and voice comparison against the same Ubuntu host."""

import contextlib
import json
import secrets
import subprocess as sp
import tempfile
import time
from pathlib import Path

from r1 import cli
from r3 import Peer, stop, until
from r5_lan import JAVA, extract, go, identity, result_path
from r5_metrics import compare
from r5_support import Lab

SERVICES = ["mc-main", "voice", "pack"]


@contextlib.contextmanager
def java(tmp, pw):
    p = sp.Popen(
        [*JAVA, "start", "profiles/test"],
        cwd=tmp,
        stdin=sp.PIPE,
        stdout=sp.PIPE,
        stderr=sp.DEVNULL,
    )
    try:
        p.stdin.write(pw + b"\n")
        p.stdin.close()
        ports = {}
        for line in p.stdout:
            if line.startswith(b"BOUND "):
                ports[line.split()[1].decode()] = int(line.split(b":")[-1])
            if line.startswith(b"READY"):
                break
        assert set(ports) == set(SERVICES) and p.poll() is None
        yield ports
    finally:
        stop(p)
        p.stdout.close()


def register(tmp, pw, token):
    p = sp.Popen(
        [tmp / "htunneld.exe", "run", "--profiles", tmp / "profiles"],
        cwd=tmp,
        stdout=sp.PIPE,
    )
    try:
        line = p.stdout.readline().decode().split()
        assert len(line) == 4 and int(line[2]) == p.pid
        with contextlib.closing(Peer(line[1])) as peer:
            peer.call(
                "profile.import",
                profileId="test",
                invite=token.decode(),
                passphrase=pw.decode(),
            )
    finally:
        stop(p)
        p.stdout.close()


def run(lab):
    path = result_path("qos")
    print("Output", path.name, flush=True)
    with path.open("x", encoding="utf8") as f:
        for budget in (12, 32):
            with (
                tempfile.TemporaryDirectory(prefix="HT-R5-LAN-") as d,
                lab.fixture(budget) as (token, direct),
            ):
                tmp = Path(d)
                extract(tmp)
                pw = ("测试口令-" + secrets.token_hex(16)).encode()
                register(tmp, pw, token)
                profile = tmp / "profiles/test"
                (profile / "instance.txt").write_text("测试实例", encoding="utf8")
                before = identity(profile)
                cli(JAVA, ["list", str(profile)], pw, dir=tmp)
                tests = ["direct", "java", "go"]
                if budget == 32:
                    tests.reverse()
                for name in tests:
                    with contextlib.ExitStack() as stack:
                        if name == "direct":
                            ports = direct
                        elif name == "java":
                            ports = stack.enter_context(java(tmp, pw))
                        else:
                            _, ports, peer = stack.enter_context(go(tmp, pw, SERVICES))
                            until(
                                lambda: (
                                    peer.tunnel()["lanes"]["voice"]["state"] == "online"
                                )
                            )
                        time.sleep(0.6)
                        row = compare(budget, name, ports, lab.host)
                        print(json.dumps(row), file=f, flush=True)
                        print(row, flush=True)
                    assert before == identity(profile)
                print(
                    "PASS R4 -> Java and back without modifying device files",
                    flush=True,
                )


if __name__ == "__main__":
    run(Lab.parse())
