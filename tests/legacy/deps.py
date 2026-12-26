import concurrent.futures as cf
import hashlib
import subprocess as s
from pathlib import Path

deps = (
    [("org/apache/sshd", "sshd-" + p, "2.21.0") for p in ("core", "common")]
    + [("org/slf4j", "slf4j-" + p, "1.7.36") for p in ("api", "simple")]
    + [("org/bouncycastle", "bcprov-jdk18on", "1.87")]
)
Path(".tools").mkdir(exist_ok=True)


def fetch(dep):
    group, a, v = dep
    jar = f"{a}-{v}.jar"
    url = f"https://repo.maven.apache.org/maven2/{group}/{a}/{v}/{jar}"
    target = Path(".tools") / jar
    s.run(
        ["curl.exe", "-fsSL", "--max-time", "90", "--retry", "2", url, "-o", target],
        check=True,
    )
    print(jar, hashlib.sha256(target.read_bytes()).hexdigest(), flush=True)


with cf.ThreadPoolExecutor(5) as pool:
    list(pool.map(fetch, deps))
