"""Launch two competing Windows pipe hosts, check all three client runtimes on the winner."""

import concurrent.futures as cf
import os
import subprocess as sp
import threading
import time
from pathlib import Path

root = Path(__file__).resolve().parents[2]
out = root / "dist/r1"
probe = out / "probe"
host = out / "htunneld.exe"
cases = root / "docs/protocol/probes/cases.tsv"


def main():
    jna = next(
        (root / ".tools/gradle-home/caches").rglob("jna-5.19.1.jar"),
        out / "jna-5.19.1.jar",
    )
    cp = os.pathsep.join(map(str, [probe, jna, root / "dist/v1/gson-2.15.0.jar"]))
    guard = threading.Barrier(2)

    def launch():
        guard.wait(3)
        return sp.Popen([host, "serve"], stdout=sp.PIPE, stderr=sp.PIPE, text=True)

    with cf.ThreadPoolExecutor(3) as pool:
        attempts = [pool.submit(launch) for _ in range(2)]
        hosts = [f.result() for f in attempts]
        try:
            deadline = time.monotonic() + 5
            while all(p.poll() is None for p in hosts) and time.monotonic() < deadline:
                time.sleep(0.02)
            assert sorted(
                [p.returncode if p.poll() is not None else -1 for p in hosts]
            ) == [
                -1,
                2,
            ], "expected exactly one R0 process"
            srv = next(p for p in hosts if p.poll() is None)
            ready, pipe, pid, instance = srv.stdout.readline().strip().split()
            assert ready == "READY" and int(pid) == srv.pid
            print("PASS exclusive single instance", flush=True)

            def check(name):
                for valid in [True, False]:
                    target = pid if valid else str(os.getpid())
                    args = [cases, pipe, target, instance, host]
                    cmd = {
                        "java": ["java", "-cp", cp, "PipeProbe", *args],
                        "dotnet": ["dotnet", probe / "PipeProbe.dll", *args],
                        "go": [host, "probe", cases, target, instance],
                    }[name]
                    result = sp.run(cmd, capture_output=True, text=True, timeout=25)
                    if valid:
                        assert result.returncode == 0 and "PASS" in result.stdout, (
                            result.stdout,
                            result.stderr[-700:],
                        )
                        print(result.stdout.strip(), flush=True)
                    else:
                        assert (
                            result.returncode != 0 and "PID mismatch" in result.stderr
                        ), result.stderr[-700:]

            jobs = [pool.submit(check, lang) for lang in ("go", "java", "dotnet")]
            for job in jobs:
                job.result()
            assert srv.poll() is None
            print("PASS all three rejected mismatched peer PID")
        finally:
            for p in hosts:
                if p.poll() is None:
                    p.terminate()
                p.wait(5)
                p.stdout.close()
                p.stderr.close()


if __name__ == "__main__":
    main()
