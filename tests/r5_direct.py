"""Short, bounded TCP/UDP reference measurement on the existing WAN test mapping."""

import json
import os
import secrets
import select
import socket
import sys
import threading
import time


def serve(address, port, budget):
    ticket = secrets.token_bytes(32)
    slots = threading.BoundedSemaphore(6)
    lock = threading.Lock()
    quota = {b"D": 2, b"E": 2}
    peers = set()
    udp_peers = set()

    def tcp(conn, ip):
        try:
            with conn:
                conn.settimeout(8)
                header = b""
                while len(header) < 33:
                    block = conn.recv(33 - len(header))
                    if not block:
                        return
                    header += block
                kind = header[:1]
                if not secrets.compare_digest(header[1:], ticket):
                    return
                with lock:
                    if not quota.get(kind):
                        return
                    peers.add(ip)
                    quota[kind] -= 1
                conn.settimeout(12)
                conn.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
                if kind == b"D":
                    start = time.monotonic()
                    payload = b"H" * (budget * 625)
                    for i in range(1000):
                        time.sleep(max(0, start + (i + 1) * 0.01 - time.monotonic()))
                        conn.sendall(payload)
                else:
                    left = 420 * 160
                    while left and (buf := conn.recv(left)):
                        conn.sendall(buf)
                        left -= len(buf)
        except OSError:
            pass
        finally:
            slots.release()

    with (
        socket.socket() as listener,
        socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as udp,
    ):
        listener.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        listener.bind((address, port))
        udp.bind((address, port))
        listener.listen(6)
        print(ticket.hex(), flush=True)
        left = 840
        deadline = time.monotonic() + 45
        done = threading.Event()

        def watch():
            try:
                os.read(sys.stdin.fileno(), 1)
            finally:
                done.set()

        threading.Thread(target=watch, daemon=True).start()
        while not done.is_set() and time.monotonic() < deadline:
            readable, _, _ = select.select([listener, udp], [], [], 0.25)
            if listener in readable:
                conn, (ip, _) = listener.accept()
                if slots.acquire(blocking=False):
                    threading.Thread(target=tcp, args=(conn, ip), daemon=True).start()
                else:
                    conn.close()
            if udp in readable:
                data, src = udp.recvfrom(161)
                if (
                    left
                    and len(data) == 160
                    and secrets.compare_digest(data[4:36], ticket)
                    and (len(udp_peers) < 2 or src in udp_peers)
                ):
                    udp_peers.add(src)
                    left -= 1
                    udp.sendto(data, src)
        print(
            json.dumps(
                {
                    "tcp_sources": len(peers),
                    "udp_sources": len({src[0] for src in udp_peers}),
                    "echo_datagrams": 840 - left,
                }
            ),
            flush=True,
        )


if __name__ == "__main__":
    mode, host, port_arg, budget_arg = sys.argv[1:]
    rate = int(budget_arg)
    if rate not in (12, 32) or not __debug__:
        raise ValueError("Unsupported test setup")
    if mode == "serve":
        serve(host, int(port_arg), rate)
    elif mode == "measure":
        from r5_metrics import compare

        token = bytes.fromhex(sys.stdin.readline().strip())
        assert len(token) == 32
        ports = dict.fromkeys(["mc-main", "voice", "pack"], int(port_arg))
        resolved = socket.gethostbyname(host)
        print(json.dumps(compare(rate, "direct", ports, resolved, token)), flush=True)
    else:
        raise ValueError("Expected serve or measure")
