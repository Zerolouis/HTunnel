"""Exercise only the empty, pre-player user service; one controlled restart."""

import contextlib
import json
import re
import secrets
import shlex
import socket
import subprocess
import tempfile
import time
from pathlib import Path

from r3 import Peer, stop, until
from r5_lan import ROOT, extract
from r5_qos import SERVICES, register
from r5_support import Lab


def run(lab):
    ssh = [
        "ssh",
        "-T",
        "-oBatchMode=yes",
        "-oStrictHostKeyChecking=yes",
        "-oConnectTimeout=6",
        lab.user + "@" + lab.host,
    ]
    cd = "cd ~/.local/share/htunnel-r5 && "
    source = (ROOT / "server/deploy/verify-empty.py").read_text(encoding="utf8")
    with tempfile.TemporaryDirectory(prefix="HT-R5-Service-") as raw:
        tmp = Path(raw)
        exe = extract(tmp)
        pw = secrets.token_hex(20)
        with subprocess.Popen(
            ssh + [cd + "exec python3 -u -c " + shlex.quote(source)],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
        ) as fixture:
            device = None
            try:
                token = fixture.stdout.readline().strip()
                if not token.startswith(b"htunnel://v1?"):
                    raise RuntimeError("Empty fixture not available")
                register(tmp, pw.encode(), token)
                device = json.loads((tmp / "profiles/test/profile.json").read_bytes())[
                    "deviceId"
                ]
                if not re.fullmatch("dev-[A-Za-z0-9_-]{22}", device):
                    device = None
                    raise ValueError("Invalid device")

                def revoke():
                    subprocess.run(
                        ssh + [cd + "./tunnelsrv revoke " + device],
                        check=True,
                        timeout=12,
                    )

                p = subprocess.Popen(
                    [exe, "run", "--profiles", tmp / "profiles"],
                    cwd=tmp,
                    stdout=subprocess.PIPE,
                )
                try:
                    line = p.stdout.readline().decode().split()
                    assert line[0] == "READY" and int(line[2]) == p.pid
                    with (
                        contextlib.closing(Peer(line[1])) as peer,
                        socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as voice,
                    ):
                        peer.call("profile.unlock", profileId="test", passphrase=pw)
                        lease = peer.acquire("verify", *SERVICES)
                        ports = {x["id"]: x["port"] for x in lease["endpoints"]}
                        voice.settimeout(3)
                        voice.connect(("127.0.0.1", ports["voice"]))

                        def check():
                            for name in ("mc-main", "pack"):
                                with socket.create_connection(
                                    ("127.0.0.1", ports[name]), timeout=5
                                ) as s:
                                    data = secrets.token_bytes(65536)
                                    s.sendall(data)
                                    s.shutdown(socket.SHUT_WR)
                                    assert s.makefile("rb").read() == data
                            msg = secrets.token_bytes(160)
                            voice.send(msg)
                            assert voice.recv(256) == msg

                        until(
                            lambda: peer.tunnel()["lanes"]["voice"]["state"] == "online"
                        )
                        check()
                        old = peer.tunnel()["lanes"]
                        assert len(old) == 3 and all(
                            lane["state"] == "online" for lane in old.values()
                        )
                        print("PASS game, voice and download online", flush=True)
                        t = time.monotonic()
                        subprocess.run(
                            ssh + ["systemctl --user restart htunnel-r5.service"],
                            check=True,
                            timeout=15,
                        )

                        def recovered():
                            lanes = peer.tunnel()["lanes"]
                            return all(
                                k in lanes
                                and lanes[k]["state"] == "online"
                                and lanes[k]["generation"] > v["generation"]
                                for k, v in old.items()
                            )

                        until(recovered, 15)
                        assert {
                            x["id"]: x["port"] for x in peer.tunnel()["endpoints"]
                        } == ports
                        check()
                        duration = time.monotonic() - t
                        print(
                            "PASS service restart, all ports stable and new traffic verified in",
                            round(duration, 3),
                            "s",
                        )
                        assert duration <= 15
                        revoke()
                        device = None
                        until(lambda: peer.tunnel()["state"] == "locked", 12)
                        assert (
                            peer.tunnel()["reason"] == "AUTH_DENIED"
                            and not peer.tunnel()["endpoints"]
                        )
                        print("PASS revoked, no mappings")
                finally:
                    stop(p)
                    p.stdout.close()
            finally:
                if device:
                    revoke()
                fixture.stdin.close()
                assert fixture.stdout.readline().strip() == b"RESTORED"
                assert fixture.wait(10) == 0
                print("PASS restored empty configuration")


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("Assertions required")
    run(Lab.parse())
