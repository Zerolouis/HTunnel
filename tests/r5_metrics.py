"""Shared traffic measurements, standard library only."""

import concurrent.futures as futures
import datetime as dt
import errno
import socket
import statistics
import time


def connect(port):
    s = socket.create_connection(("127.0.0.1", port), timeout=10)
    s.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
    return s


def latency(port, n):
    with connect(port) as s:
        s.sendall(b"E")
        t = time.perf_counter()
        values = []
        for i in range(n + 20):
            packet = i.to_bytes(4, "big") + bytes(156)
            start = time.perf_counter()
            s.sendall(packet)
            msg = b""
            while len(msg) < len(packet):
                data = s.recv(len(packet) - len(msg))
                if not data:
                    raise EOFError
                msg += data
            end = time.perf_counter()
            assert msg == packet
            if i >= 20:
                values.append((end - start) * 1000)
            time.sleep(max(0, t + (i + 1) * 0.02 - time.perf_counter()))
    return dict(
        rtt_median_ms=round(statistics.median(values), 3),
        rtt_p95_ms=round(sorted(values)[(len(values) * 95 - 1) // 100], 3),
        rtt_max_ms=round(max(values), 3),
    )


def transfer(port, process, command):
    def cpu():
        v = process.cpu_times()
        return v.user + v.system

    with connect(port) as s:
        data = bytearray(256 * 1024)
        prev = b""
        n = 0
        base = cpu()
        start = time.perf_counter()
        s.sendall(command)
        while k := s.recv_into(data):
            n += k
            prev = bytes(data[k - 8 : k]) if k >= 8 else (prev + data[:k])[-8:]
        elapsed = time.perf_counter() - start
        usage = 100 * (cpu() - base) / elapsed
        assert n > 8 and int.from_bytes(prev, "big") == n - 8
        return dict(
            received=n - 8,
            elapsed=round(elapsed, 4),
            mbps=round((n - 8) * 8 / 1e6 / elapsed, 2),
            cpu_pct=round(usage, 2),
            peak_mib=round(process.memory_info().peak_wset / 2**20, 2),
        )


def download(port, budget, host="127.0.0.1", ticket=b""):
    with socket.create_connection((host, port), timeout=15) as s:
        if ticket:
            s.sendall(b"D" + ticket)
            deadline = time.monotonic() + 10
        n = 0
        while True:
            if ticket:
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    break
                s.settimeout(remaining)
            try:
                chunk = s.recv(131072)
            except TimeoutError:
                if ticket:
                    break
                raise
            if not chunk:
                break
            assert chunk == b"H" * len(chunk)
            n += len(chunk)
        if ticket:
            assert 0 < n <= budget * 625000
        else:
            assert n == budget * 625000
        return n, time.monotonic()


def probe(port, udp, host="127.0.0.1", ticket=b"", sent_until=None):
    padding = ticket.ljust(156, b"\0") if udp else bytes(156)
    with socket.socket(
        socket.AF_INET, socket.SOCK_DGRAM if udp else socket.SOCK_STREAM
    ) as sock:
        sock.settimeout(2)
        sock.connect((host, port))
        if not udp:
            sock.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
            if ticket:
                sock.sendall(b"E" + ticket)
        sent = {}
        delays = {}
        failed = 0
        start = time.monotonic()

        def receive():
            while len(delays) < 420 and time.monotonic() < start + 11:
                try:
                    buf = sock.recv(160)
                    if not buf:
                        return
                    while not udp and len(buf) < 160:
                        more = sock.recv(160 - len(buf))
                        if not more:
                            return
                        buf += more
                except TimeoutError:
                    if ticket and time.monotonic() < start + 8.4:
                        continue
                    return
                except OSError as exc:
                    if (
                        udp
                        and ticket
                        and exc.errno in (errno.ENETUNREACH, errno.EHOSTUNREACH)
                    ):
                        continue
                    raise
                end = time.monotonic()
                k = int.from_bytes(buf[:4], "big")
                if k in sent and buf[4:] == padding:
                    delays[k] = (end - sent[k]) * 1000

        with futures.ThreadPoolExecutor(1) as worker:
            receiver = worker.submit(receive)
            for k in range(420):
                time.sleep(max(0, start + k * 0.02 - time.monotonic()))
                msg = k.to_bytes(4, "big") + padding
                sent[k] = time.monotonic()
                try:
                    sock.sendall(msg)
                except OSError as exc:
                    if (
                        not udp
                        or not ticket
                        or exc.errno not in (errno.ENETUNREACH, errno.EHOSTUNREACH)
                    ):
                        raise
                    failed += int(k >= 20)
            if sent_until is not None:
                sent_until["udp" if udp else "tcp"] = time.monotonic()
            receiver.result(timeout=5)
        d = sorted(v for k, v in delays.items() if k >= 20)
        assert len(d) > 0
        return dict(
            sent=400,
            **({"send_errors": failed} if ticket and udp else {}),
            received=len(d),
            median_ms=round(statistics.median(d), 3),
            p95_ms=round(d[(95 * len(d) - 1) // 100], 3),
            max_ms=round(d[-1], 3),
            over_100_ms=sum(x > 100 for x in d),
        )


def compare(budget, name, ports, address, ticket=b""):
    host = address if name == "direct" else "127.0.0.1"
    out = dict(
        time=dt.datetime.now().astimezone().isoformat(timespec="seconds"),
        client=name,
        budget_mbps=budget,
    )
    with futures.ThreadPoolExecutor(4) as pool:
        for mode in ["idle", "loaded"]:
            if mode == "loaded":
                start = time.monotonic()
                files = [
                    pool.submit(download, ports["pack"], budget, host, ticket)
                    for _ in range(2)
                ]
                time.sleep(0.6)
            # A missing UDP reply can extend the receiver's timeout beyond
            # the download. Check the last send, excluding that drain time.
            sent_until = {}
            game = pool.submit(probe, ports["mc-main"], False, host, ticket, sent_until)
            voice = pool.submit(probe, ports["voice"], True, host, ticket, sent_until)
            out[mode] = {}
            for proto, task in (("tcp", game), ("udp", voice)):
                try:
                    out[mode][proto] = task.result()
                except (OSError, AssertionError) as exc:
                    if not ticket:
                        raise
                    out[mode][proto] = {
                        "error": type(exc).__name__,
                        "errno": getattr(exc, "errno", None),
                    }
            if mode == "loaded":
                probes_end = max(sent_until.values(), default=float("inf"))
                try:
                    data = [task.result() for task in files]
                except (OSError, AssertionError) as exc:
                    if not ticket:
                        raise
                    out["download_error"] = type(exc).__name__
                    return out
                out["probe_overlap"] = all(end > probes_end for _, end in data)
                out["bulk_bytes"] = sum(n for n, _ in data)
                out["bulk_mbps"] = round(
                    out["bulk_bytes"] * 8 / 1e6 / (max(end for _, end in data) - start),
                    3,
                )
                if ticket:
                    out["sample_seconds"] = round(
                        max(end for _, end in data) - start, 4
                    )
                    out["expected_bytes"] = budget * 1250000
                else:
                    assert out["bulk_bytes"] == budget * 1250000
    return out
