"""WSL test driver, one private working directory and one invitation per pair."""

import datetime as dt
import json
import os
import secrets
import subprocess as sp
import sys
import tempfile
import time
from pathlib import Path
from types import SimpleNamespace

from r5_metrics import compare, latency, transfer


class LinuxProcess:
    def __init__(self, pid):
        self.base = Path("/proc") / str(pid)

    def cpu_times(self):
        fields = (self.base / "stat").read_text().rsplit(")", 1)[1].split()
        ticks = os.sysconf("SC_CLK_TCK")
        return SimpleNamespace(
            user=int(fields[11]) / ticks, system=int(fields[12]) / ticks
        )

    def memory_info(self):
        kb = {
            p[0].rstrip(":"): int(p[1]) * 1024
            for line in (self.base / "status").read_text().splitlines()
            if (p := line.split()) and p[0] in ("VmHWM:", "VmRSS:")
        }
        return SimpleNamespace(peak_wset=kb["VmHWM"], rss=kb["VmRSS"])


def run(budget, pair):
    assert budget in (0, 12, 32) and 1 <= pair <= 5
    base = Path.cwd()
    java = [
        str(base / "java21/bin/java"),
        "-Xmx192m",
        "-Djava.net.preferIPv4Stack=true",
        "-cp",
        str(base / "*"),
        "htunnel.Cli",
    ]
    ids = ["mc-main", "voice", "pack"] if budget else ["mc-main"]
    commands = {"java": [*java, "start", "profile"], "go": [str(base / "r5wan"), *ids]}
    password = secrets.token_hex(20).encode() + b"\n"
    invite = sys.stdin.buffer.readline()
    assert invite.startswith(b"htunnel://v1?")
    with tempfile.TemporaryDirectory(dir=base) as tmp:
        imp = sp.run(
            [*java, "import", "profile"],
            input=invite + password,
            cwd=tmp,
            capture_output=True,
            timeout=25,
        )
        if imp.returncode:
            raise RuntimeError("registration failed")
        for name in ["java", "go"] if pair % 2 else ["go", "java"]:
            start = time.monotonic()
            p = sp.Popen(
                commands[name],
                cwd=tmp,
                stdin=sp.PIPE,
                stdout=sp.PIPE,
                stderr=sp.DEVNULL,
            )
            try:
                p.stdin.write(password)
                p.stdin.flush()
                ports = {}
                ready = False
                for line in p.stdout:
                    if line.startswith(b"BOUND "):
                        ports[line.split()[1].decode()] = int(line.split(b":")[-1])
                    if line.startswith(b"READY"):
                        ready = True
                        break
                if not ready or set(ports) != set(ids):
                    raise RuntimeError(name + " startup failed")
                startup = round(1000 * (time.monotonic() - start), 2)
                time.sleep(1)
                if budget:
                    row = compare(budget, name, ports, "127.0.0.1")
                else:
                    proc = LinuxProcess(p.pid)
                    port = ports["mc-main"]
                    idle = round(proc.memory_info().rss / 2**20, 2)
                    timing = latency(port, 200)
                    transfer(port, proc, b"W")
                    row = dict(
                        time=dt.datetime.now()
                        .astimezone()
                        .isoformat(timespec="seconds"),
                        client=name,
                        idle_mib=idle,
                        **timing,
                        **transfer(port, proc, b"B"),
                    )
                print(json.dumps(dict(pair=pair, start_ms=startup, **row)), flush=True)
            finally:
                p.terminate()
                try:
                    p.wait(timeout=6)
                except sp.TimeoutExpired:
                    p.kill()
                    p.wait()
                p.stdin.close()
                p.stdout.close()


if __name__ == "__main__":
    run(int(sys.argv[1]), int(sys.argv[2]))
