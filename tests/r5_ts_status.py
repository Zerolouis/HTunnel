"""One TeamSpeak UDP greeting. Never log in, join a channel or transmit audio.
Wire format: https://github.com/ReSpeak/tsdeclarations/blob/master/ts3protocol.md#21-packet-0-client---server
"""

import secrets
import socket
import struct
import sys
import time


def status(host, port):
    now = int(time.time())
    tag = secrets.token_bytes(4)
    data = struct.pack(
        ">8sHHBIBI4s8x", b"TS3INIT1", 101, 0, 0xA8, now - 1356998400, 0, now, tag
    )
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as s:
        s.settimeout(5)
        s.connect((host, port))
        start = time.monotonic()
        s.send(data)
        response = s.recv(1024)
        elapsed = round((time.monotonic() - start) * 1000, 2)
        if (
            len(response) != 32
            or response[:10] != data[:10]
            or response[10] & 15 != 8
            or response[11] != 1
            or response[-4:] != tag[::-1]
        ):
            raise ValueError("TeamSpeak greeting not confirmed")
        return {"init_reply": True, "rtt_ms": elapsed}


if __name__ == "__main__":
    print(status(sys.argv[1], int(sys.argv[2])))
