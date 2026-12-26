"""Isolated V1 exercise. No connection leaves 127.0.0.1."""

import concurrent.futures as cf
import contextlib
import json
import os
import pathlib
import socket
import statistics
import subprocess as sp
import tempfile
import threading
import time

from e2e import JAVA, ROOT, SERVER, bind, choose, tcp_echo, udp_echo


def download(l):
    def send(s):
        with s:
            s.settimeout(15)
            s.sendall(os.urandom(5000000))

    while True:
        try:
            s, _ = l.accept()
        except TimeoutError:
            continue
        except OSError:
            break
        threading.Thread(target=send, args=(s,), daemon=True).start()


def process(context, args, dir, secret=None):
    p = sp.Popen(args, cwd=dir, stdin=sp.PIPE, stdout=sp.PIPE, stderr=sp.STDOUT)

    def release():
        if p.poll() is None:
            p.kill()
        p.wait(5)
        p.stdin.close()
        p.stdout.close()

    context.callback(release)
    if secret:
        p.stdin.write(secret)
        p.stdin.flush()
    ports = {}
    for line in p.stdout:
        if line.startswith(b"BOUND"):
            words = line.split()
            ports[words[1].decode()] = int(words[-1].split(b":")[-1])
        if line.startswith(b"READY"):
            return ports
    raise RuntimeError("fixture failed to start")


def read_bulk(addr):
    with socket.create_connection(addr, timeout=10) as s:
        count = 0
        while True:
            try:
                data = s.recv(65536)
            except TimeoutError:
                print("timeout with", count, flush=True)
                raise
            if not data:
                break
            count += len(data)
        return count


def measure(port, udp):
    with socket.socket(
        socket.AF_INET, socket.SOCK_DGRAM if udp else socket.SOCK_STREAM
    ) as s:
        s.settimeout(2)
        if not udp:
            s.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
        s.connect(("127.0.0.1", port))
        d = []
        start = time.monotonic()
        for i in range(220):
            msg = i.to_bytes(4, "big") + bytes(156)
            t = time.perf_counter_ns()
            s.sendall(msg)
            received = s.recv(160)
            while len(received) < 160 and not udp:
                part = s.recv(160 - len(received))
                if not part:
                    raise EOFError
                received += part
            assert msg == received
            if i >= 20:
                d.append((time.perf_counter_ns() - t) / 1e6)
            time.sleep(max(0, start + (i + 1) * 0.02 - time.monotonic()))
        return dict(
            n=len(d),
            median_ms=round(statistics.median(d), 3),
            p95_ms=round(sorted(d)[189], 3),
            max_ms=round(max(d), 3),
        )


def main():
    with (
        tempfile.TemporaryDirectory() as tmp,
        bind() as tcp,
        bind(True) as udp,
        bind() as bulk,
        contextlib.ExitStack() as ctx,
    ):
        tcp.listen()
        bulk.listen()
        for fn, s in [(tcp_echo, tcp), (udp_echo, udp), (download, bulk)]:
            threading.Thread(target=fn, args=(s,), daemon=True).start()
        hs = choose()

        def run(*args):
            return sp.run(
                [SERVER, *args], cwd=tmp, capture_output=True, check=True, timeout=8
            ).stdout.strip()

        run("init")
        path = pathlib.Path(tmp) / "config.yaml"
        y = (
            path.read_text(encoding="utf8")
            .replace(":22222", ":" + str(hs))
            .replace(":25565", ":" + str(tcp.getsockname()[1]))
            .replace(":24454", ":" + str(udp.getsockname()[1]))
            .replace("policy: fixed", "policy: dynamic")
            .replace("policy: preferred", "policy: dynamic")
            .replace("bulk_total_mbps: 80", "bulk_total_mbps: 12")
        )
        y += f"""
  - id: pack
    name: test
    kind: generic
    protocol: tcp
    target: "127.0.0.1:{bulk.getsockname()[1]}"
    default_local_port: 30033
    lane: bulk
    port_policy: dynamic
"""
        path.write_text(y, encoding="utf8")
        run("group-create", "--name", "test", "--apps", "mc-main,voice,pack")
        token = run(
            "group-export", "--format", "v1", "--name", "test", "--port", str(hs)
        )
        process(ctx, [SERVER, "serve"], tmp)
        pw = os.urandom(16).hex().encode() + b"\n"
        sp.run(
            [*JAVA, "import", "profile"],
            input=token + b"\n" + pw,
            cwd=tmp,
            capture_output=True,
            timeout=20,
            check=True,
        )
        ports = process(ctx, [*JAVA, "start", "profile"], tmp, pw)
        assert len(ports) == 3
        time.sleep(0.8)
        result = {}
        with cf.ThreadPoolExecutor(4) as pool:
            for mode in ["direct", "tunnel", "loaded"]:
                if mode == "loaded":
                    t0 = time.monotonic()
                    files = [
                        pool.submit(read_bulk, ("127.0.0.1", ports["pack"]))
                        for _ in range(2)
                    ]
                    time.sleep(0.5)
                t = pool.submit(
                    measure,
                    tcp.getsockname()[1] if mode == "direct" else ports["mc-main"],
                    False,
                )
                u = pool.submit(
                    measure,
                    udp.getsockname()[1] if mode == "direct" else ports["voice"],
                    True,
                )
                result[mode] = {"tcp": t.result(), "udp": u.result()}
                if mode == "loaded":
                    total = sum(x.result() for x in files)
                    assert total == 10000000
                    result["bulk_mbps"] = round(
                        total * 8 / 1e6 / (time.monotonic() - t0), 3
                    )
                    assert result["bulk_mbps"] < 12.5
        print(json.dumps(result))
        dest = ROOT / "dist/results/local_v1.json"
        dest.parent.mkdir(exist_ok=True, parents=True)
        dest.write_text(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
