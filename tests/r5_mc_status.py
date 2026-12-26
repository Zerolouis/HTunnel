"""Minecraft Java server-list status, without logging in or returning MOTD/player names."""

import io
import json
import socket
import struct
import sys
import time


def varint(n):
    result = bytearray()
    while n > 127:
        result.append((n & 127) | 128)
        n >>= 7
    result.append(n)
    return bytes(result)


def readint(f):
    n = 0
    for i in range(5):
        b = f.read(1)
        if not b:
            raise EOFError("Incomplete status response")
        n |= (b[0] & 127) << (7 * i)
        if b[0] < 128:
            return n
    raise ValueError("Bad status frame")


def status(host, port):
    name = host.encode("idna")
    hello = (
        b"\x00"
        + varint(763)
        + varint(len(name))
        + name
        + struct.pack(">H", port)
        + b"\x01"
    )
    with socket.create_connection((host, port), timeout=8) as s, s.makefile("rb") as f:
        s.sendall(varint(len(hello)) + hello + b"\x01\x00")
        frame = readint(f)
        if frame > 2**21:
            raise ValueError("Invalid status packet")
        # Some modded servers append extension bytes after the status JSON.
        body = io.BytesIO(f.read(frame))
        if readint(body) != 0:
            raise ValueError("Unexpected packet type")
        n = readint(body)
        if n > frame - body.tell():
            raise ValueError("Unexpected response size")
        doc = json.loads(body.read(n))
        stamp = time.monotonic_ns()
        packet = b"\x09\x01" + struct.pack(">Q", stamp)
        s.sendall(packet)
        if f.read(10) != packet:
            raise ValueError("Server did not confirm ping")
        return dict(
            version=doc["version"]["name"][:64],
            protocol=doc["version"]["protocol"],
            pong_ms=round((time.monotonic_ns() - stamp) / 1e6, 2),
        )


if __name__ == "__main__":
    print(json.dumps(status(sys.argv[1], int(sys.argv[2]))))
