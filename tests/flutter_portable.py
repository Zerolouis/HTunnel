"""Real SSH enrollment + two sessions through the portable controller, no real device keys."""

import json
import secrets
import socket
import subprocess as sp
import tempfile
import threading
from pathlib import Path

from e2e import ROOT, bind, choose, tcp_echo, udp_echo
from r1 import process
from r3 import until


def check():
    with (
        tempfile.TemporaryDirectory() as raw,
        bind(address="127.0.0.2") as tcp,
        bind(True, "127.0.0.2") as udp,
    ):
        tmp = Path(raw)
        helper = tmp / "portable.exe"
        server = ROOT / "dist/server/tunnelsrv.exe"
        sp.run(
            [
                "go",
                "-C",
                ROOT / "client",
                "build",
                "-tags",
                "portable",
                "-o",
                helper,
                "./cmd/htunnel-ui",
            ],
            check=True,
        )
        tcp.listen()
        for sock, fn in [(tcp, tcp_echo), (udp, udp_echo)]:
            threading.Thread(target=fn, args=(sock,), daemon=True).start()

        def ctl(*a):
            return (
                sp.run(
                    [server, *a], cwd=tmp, timeout=10, check=True, capture_output=True
                )
                .stdout.strip()
                .decode()
            )

        ctl("init")
        port = choose()
        config = tmp / "config.yaml"
        config.write_text(
            config.read_text(encoding="utf8")
            .replace(":22222", f":{port}")
            .replace("127.0.0.1:25565", f"127.0.0.2:{tcp.getsockname()[1]}")
            .replace("127.0.0.1:24454", f"127.0.0.2:{udp.getsockname()[1]}"),
            encoding="utf8",
        )
        ctl("group-create", "--name", "test", "--apps", "mc-main,voice")
        key = secrets.token_urlsafe(32)
        with process([server, "serve"], tmp):
            for n in range(2):
                with sp.Popen([helper], stdin=sp.PIPE, stdout=sp.PIPE) as proc:

                    def call(method, error=None, **params):
                        req = {
                            "method": method,
                            "params": params,
                            "root": str(tmp / "profiles"),
                            "secret": key,
                        }
                        proc.stdin.write(json.dumps(req).encode() + b"\n")
                        proc.stdin.flush()
                        reply = json.loads(proc.stdout.readline())
                        assert reply.get("error") == error, (method, reply.get("error"))
                        return reply.get("result")

                    try:
                        call("profile.unlock", "INVALID_PARAMS", profileId="../escape")
                        if n == 0:
                            link = ctl(
                                "group-export",
                                "--name",
                                "test",
                                "--host",
                                "localhost",
                                "--port",
                                str(port),
                            )
                            call("profile.import", profileId="Test", invite=link)
                        assert call("profile.list")["profiles"] == ["Test"]
                        call("profile.unlock", profileId="Test")
                        local = choose()
                        result = call(
                            "session.acquire",
                            profileId="Test",
                            required=["mc-main", "voice"],
                            ports={"mc-main": local},
                        )
                        ports = {e["id"]: e["port"] for e in result["endpoints"]}
                        assert ports == {
                            "mc-main": local,
                            "voice": udp.getsockname()[1],
                        }
                        until(
                            lambda: (
                                call("status.get")["tunnel"]["lanes"]["voice"]["state"]
                                == "online"
                            )
                        )
                        with (
                            socket.create_connection(
                                ("127.0.0.1", local), timeout=4
                            ) as game,
                            bind(True) as audio,
                        ):
                            game.sendall(b"game")
                            assert game.recv(4) == b"game"
                            audio.sendto(b"voice", ("127.0.0.1", ports["voice"]))
                            assert audio.recv(5) == b"voice"
                        snap = call("status.get")["tunnel"]
                        assert snap["uploadedBytes"] == snap["downloadedBytes"] == 9
                        call("profile.delete", "CONFIRM_REQUIRED", profileId="Test")
                        call(
                            "profile.delete",
                            "PROFILE_BUSY",
                            profileId="Test",
                            confirm=True,
                        )
                        call("session.release", leaseId=result["leaseId"])
                        assert not call("status.get")["leases"]
                        if n == 1:
                            call("profile.unlock", profileId="Test")
                            call("profile.delete", profileId="Test", confirm=True)
                            assert not call("profile.list")["profiles"]
                            assert call("status.get")["tunnel"]["state"] == "locked"
                            assert not (tmp / "profiles/Test").exists()
                            call("profile.import", profileId="Test", invite=link)
                            assert call("profile.list")["profiles"] == ["Test"]
                    finally:
                        proc.stdin.close()
        print(
            "PASS portable encrypted identity, restart, custom TCP and default UDP, traffic, release"
        )


if __name__ == "__main__":
    check()
