"""Sustained LAN transfer with three live lanes. Only aggregate measurements are persisted."""

import concurrent.futures
import datetime
import json
import secrets
import socket
import sys
import tempfile
import threading
import time
from pathlib import Path

import psutil
from r3 import until
from r5_lan import extract, go, result_path
from r5_qos import SERVICES, register
from r5_support import Lab

BLOCK = 30000


def read(s, n):
    data = bytearray()
    while len(data) < n:
        chunk = s.recv(n - len(data))
        if not chunk:
            raise EOFError("Unexpected end of stream")
        data.extend(chunk)
    return data


def echoes(port, udp, done):
    with socket.socket(
        socket.AF_INET, socket.SOCK_DGRAM if udp else socket.SOCK_STREAM
    ) as s:
        s.settimeout(5)
        s.connect(("127.0.0.1", port))
        if not udp:
            s.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
        seq = 0
        worst = 0
        while not done.is_set():
            msg = seq.to_bytes(8, "big") + bytes(152)
            start = time.monotonic()
            s.sendall(msg)
            reply = s.recv(161) if udp else read(s, 160)
            assert reply == msg
            elapsed = time.monotonic() - start
            worst = max(elapsed, worst)
            seq += 1
            done.wait(max(0, 0.2 - elapsed))
        return dict(received=seq, max_ms=round(worst * 1000, 3))


def run(lab, seconds=1800):
    if not __debug__ or seconds not in (15, 1800):
        raise ValueError("Use 15 or 1800 seconds with assertions enabled")
    path = result_path("soak")
    print(path.name, flush=True)

    def log(**values):
        values["time"] = (
            datetime.datetime.now().astimezone().isoformat(timespec="seconds")
        )
        with path.open("a", encoding="utf8") as f:
            print(json.dumps(values), file=f)
        print(values, flush=True)

    with (
        tempfile.TemporaryDirectory(prefix="HT-R5-Soak-") as raw,
        lab.fixture(12, soak=seconds) as token,
    ):
        tmp = Path(raw)
        pw = secrets.token_hex(16).encode()
        extract(tmp)
        register(tmp, pw, token)
        with (
            go(tmp, pw, SERVICES) as (daemon, ports, peer),
            concurrent.futures.ThreadPoolExecutor(2) as pool,
        ):
            proc = psutil.Process(daemon.pid)
            until(lambda: peer.tunnel()["lanes"]["voice"]["state"] == "online")
            done = threading.Event()
            tcp = pool.submit(echoes, ports["mc-main"], False, done)
            udp = pool.submit(echoes, ports["voice"], True, done)
            try:
                with socket.create_connection(
                    ("127.0.0.1", ports["pack"]), timeout=10
                ) as bulk:
                    padding = b"H" * (BLOCK - 8)
                    start = last = time.monotonic()
                    gap = 0
                    pauses = 0
                    generations = None
                    for i in range(seconds * 50):
                        block = read(bulk, BLOCK)
                        now = time.monotonic()
                        assert (
                            block[:8] == i.to_bytes(8, "big") and block[8:] == padding
                        )
                        gap = max(gap, now - last)
                        pauses += int(now - last > 1)
                        last = now
                        if (i + 1) % 50 == 0:
                            for task in (tcp, udp):
                                if task.done():
                                    task.result()
                                    raise RuntimeError("Probe stopped")
                        if i == 49 or (i + 1) % 3000 == 0 or i + 1 == seconds * 50:
                            state = peer.tunnel()
                            assert not state.get("udpDropped", 0)
                            lanes = state["lanes"]
                            assert set(lanes) == {"game", "voice", "bulk"}
                            assert all(l["state"] == "online" for l in lanes.values())
                            current = {k: v["generation"] for k, v in lanes.items()}
                            if generations is None:
                                generations = current
                            assert current == generations
                            log(
                                elapsed=round(now - start, 3),
                                received=(i + 1) * BLOCK,
                                max_gap_ms=round(gap * 1000, 3),
                                over_1s=pauses,
                                rss_mib=round(proc.memory_info().rss / 2**20, 2),
                                handles=proc.num_handles(),
                                generations=current,
                            )
                    assert bulk.recv(1) == b""
            finally:
                done.set()
            stats = dict(
                tcp=tcp.result(),
                udp=udp.result(),
                mbps=round(seconds * 12 / (last - start), 3),
            )
            assert last - start >= seconds - 0.1
            assert all(stats[k]["received"] >= seconds * 4 for k in ("tcp", "udp"))
        assert not proc.is_running()
    log(done=True, **stats)


if __name__ == "__main__":
    quick = "--quick" in sys.argv
    if quick:
        sys.argv.remove("--quick")
    run(Lab.parse(), 15 if quick else 1800)
