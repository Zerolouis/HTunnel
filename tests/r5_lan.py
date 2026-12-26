"""R5 private LAN benchmarks. Imports the local harness only, never a WAN fixture."""

import contextlib
import datetime as dt
import hashlib
import json
import secrets
import subprocess as sp
import tempfile
import time
import zipfile
from pathlib import Path

import psutil
from e2e import JAVA as BASE_JAVA
from e2e import ROOT
from r1 import cli, process
from r3 import Peer, stop
from r5_metrics import latency, transfer
from r5_support import Lab

OUT = ROOT / "dist/results"
JAVA = [BASE_JAVA[0], "-Xmx192m", *BASE_JAVA[1:]]
FLUTTER = ROOT / "release/flutter/HTunnel-Flutter-Windows-x64.zip"


def result_path(label):
    OUT.mkdir(exist_ok=True, parents=True)
    return OUT / f"r5_{label}_{time.strftime('%Y%m%d_%H%M%S')}.jsonl"


def extract(tmp):
    with zipfile.ZipFile(FLUTTER) as z:
        exe = Path(z.extract("htunneld.exe", tmp))
    assert exe.read_bytes() == (ROOT / "dist/flutter/htunneld.exe").read_bytes()
    return exe


def identity(directory):
    return {
        name: hashlib.sha256((directory / name).read_bytes()).digest()
        for name in ("profile.json", "device.key", "instance.txt")
    }


@contextlib.contextmanager
def go(tmp, password, ids):
    proc = sp.Popen(
        [tmp / "htunneld.exe", "run", "--profiles", tmp / "profiles"],
        cwd=tmp,
        stdout=sp.PIPE,
    )
    try:
        line = proc.stdout.readline().decode().split()
        if len(line) != 4 or line[0] != "READY" or int(line[2]) != proc.pid:
            raise RuntimeError(
                "R4 daemon unavailable. Leave existing user sessions untouched."
            )
        with contextlib.closing(Peer(line[1])) as peer:
            peer.call("profile.unlock", profileId="test", passphrase=password.decode())
            lease = peer.acquire("bench", *ids)
            try:
                yield proc, {e["id"]: e["port"] for e in lease["endpoints"]}, peer
            finally:
                peer.call("session.release", leaseId=lease["leaseId"])
                assert peer.tunnel()["state"] == "locked"
    finally:
        stop(proc)
        proc.stdout.close()


@contextlib.contextmanager
def single(name, tmp, pw):
    if name == "java":
        with process([*JAVA, "start", "profiles/test"], tmp, pw) as (p, port):
            yield p, port
    else:
        with go(tmp, pw, ["mc-main"]) as (p, ports, _):
            yield p, ports["mc-main"]


def run(lab):
    pw = secrets.token_hex(16).encode()
    path = result_path("throughput")
    print("Output", path.name, flush=True)
    with (
        tempfile.TemporaryDirectory(prefix="HT-R5-") as raw,
        lab.fixture() as token,
        path.open("x", encoding="utf8") as f,
    ):
        tmp = Path(raw)
        extract(tmp)
        profile = tmp / "profiles/test"
        cli(JAVA, ["import", str(profile)], token + b"\n" + pw, dir=tmp)
        (profile / "instance.txt").write_text("临时测试实例", encoding="utf8")
        before = identity(profile)
        order = ["java", "go"]
        for pair in range(1, 6):
            for impl in order:
                t = time.perf_counter()
                with single(impl, tmp, pw) as (p, port):
                    ready = round((time.perf_counter() - t) * 1000, 2)
                    proc = psutil.Process(p.pid)
                    time.sleep(0.5)
                    idle = round(proc.memory_info().rss / 2**20, 2)
                    lat = latency(port, 200)
                    transfer(port, proc, b"W")
                    load = transfer(port, proc, b"B")
                    row = dict(
                        time=dt.datetime.now()
                        .astimezone()
                        .isoformat(timespec="seconds"),
                        pair=pair,
                        client=impl,
                        start_ms=ready,
                        idle_mib=idle,
                        **lat,
                        **load,
                    )
                assert before == identity(profile)
                print(json.dumps(row), file=f, flush=True)
                print(row, flush=True)
            order.reverse()
        cli(JAVA, ["list", str(profile)], pw, dir=tmp)
        assert before == identity(profile)
        print(
            "PASS Java -> R4 -> Java, unchanged profile, key and instance", flush=True
        )


if __name__ == "__main__":
    run(Lab.parse())
