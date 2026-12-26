"""Validate the entire paired run, then generate a Markdown report. Never merge partial results."""

import argparse
import json
import math
from pathlib import Path
from statistics import median

LABELS = {"direct": "直连", "java": "Java Alpha", "go": "Go R4"}


def read(path):
    return [
        json.loads(line)
        for line in path.read_text(encoding="utf8").splitlines()
        if line
    ]


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def throughput_medians(throughput):
    require(len(throughput) == 10, "需要同一批次的五组对照")
    for i, row in enumerate(throughput):
        require(
            row["pair"] == i // 2 + 1
            and row["client"] == ("java", "go", "go", "java")[i % 4],
            "轮次或顺序不匹配",
        )
        require(
            29 <= row["elapsed"] <= 35
            and row["received"] > 0
            and math.isclose(
                row["received"] * 8 / row["elapsed"] / 1e6, row["mbps"], abs_tol=0.02
            ),
            "吞吐数据未通过字节数校验",
        )
    by_impl = {}
    for impl in ("java", "go"):
        rows = [r for r in throughput if r["client"] == impl]
        by_impl[impl] = {
            k: median(r[k] for r in rows)
            for k in [
                "mbps",
                "cpu_pct",
                "start_ms",
                "idle_mib",
                "peak_mib",
                "rtt_median_ms",
            ]
        }
    return by_impl


def summarize(throughput, qos):
    require(len(qos) == 6, "两档预算均须包含直连、Java 和 Go")
    by_impl = throughput_medians(throughput)
    j, g = by_impl["java"], by_impl["go"]
    ratio = 100 * g["mbps"] / j["mbps"]
    lines = [
        "## 单流吞吐与客户端进程资源",
        "",
        f"Go 中位吞吐为 Java 的 **{ratio:.2f}%**，{'达到' if ratio >= 90 else '未达到'}同期 90% 目标。CPU 用量相对变化 {(g['cpu_pct'] / j['cpu_pct'] - 1) * 100:+.1f}%，峰值工作集相对变化 {(g['peak_mib'] / j['peak_mib'] - 1) * 100:+.1f}%。",
        "",
        "| 客户端 | 吞吐 Mbps | CPU 单核占比 | 冷启动 ms | 空闲 MiB | 峰值 MiB | TCP P50 ms |",
        "|---|---:|---:|---:|---:|---:|---:|",
    ]
    for impl, r in by_impl.items():
        lines.append(
            f"| {LABELS[impl]} | {r['mbps']:.2f} | {r['cpu_pct']:.2f}% | {r['start_ms']:.2f} | {r['idle_mib']:.2f} | {r['peak_mib']:.2f} | {r['rtt_median_ms']:.3f} |"
        )
    lines += [
        "",
        "各项取五轮中位数。每轮使用独立进程，200 个有效回显后预热 2 秒，再连续接收 30 秒。CPU 按进程用户态及内核态用时合计除以下载用时，100% 对应一个逻辑核。冷启动从创建进程到取得端口。结果只包含 Java CLI 或 Go 后台进程，不含桌面和完整启动器。",
        "",
        "## 游戏与语音模拟",
        "",
        "每个状态同时发送 TCP 和 UDP 回显，单包 160 字节，间隔 20 毫秒，各预热 20 次后统计 400 次。下载期间并发拉取两个文件。表内延迟为往返时间，单位为毫秒。超时列合计两种协议中超过 100 毫秒的回显，缺失列包括未收到或校验不通过的回显。",
        "",
        "| 预算 Mbps | 客户端 | 实测 Mbps | TCP P50 / P95 / 最大 | TCP P50 增量 | UDP P50 / P95 / 最大 | 超时 | 缺失 |",
        "|---:|---|---:|---|---:|---|---:|---:|",
    ]
    samples = received = slow = 0
    deltas = []
    for budget in (12, 32):
        block = {r["client"]: r for r in qos if r["budget_mbps"] == budget}
        require(set(block) == set(LABELS), "对照组不齐")
        for mode in ("idle", "loaded"):
            for impl, name in LABELS.items():
                r = block[impl]
                require(
                    r["probe_overlap"] and r["bulk_bytes"] == budget * 1250000,
                    "下载未覆盖整段回显或文件长度不符",
                )
                tcp, udp = r[mode]["tcp"], r[mode]["udp"]
                delta = tcp["median_ms"] - block["direct"][mode]["tcp"]["median_ms"]
                if impl == "go":
                    deltas.append(delta)
                ms = []
                over = miss = 0
                for stat in [tcp, udp]:
                    require(
                        stat["sent"] == 400
                        and 0 < stat["received"] <= 400
                        and stat["median_ms"] <= stat["p95_ms"] <= stat["max_ms"],
                        "回显数据不一致",
                    )
                    samples += stat["sent"]
                    received += stat["received"]
                    slow += stat["over_100_ms"]
                    over += stat["over_100_ms"]
                    miss += stat["sent"] - stat["received"]
                    ms.append(
                        " / ".join(
                            f"{stat[k]:.3f}" for k in ("median_ms", "p95_ms", "max_ms")
                        )
                    )
                rate = "空闲" if mode == "idle" else str(r["bulk_mbps"])
                lines.append(
                    f"| {budget} | {name} | {rate} | {ms[0]} | {delta:+.3f} | {ms[1]} | {over} | {miss} |"
                )
    lines += [
        "",
        f"共收到 **{received:,} / {samples:,}** 次有效回显，其中 {slow} 次超过 100 毫秒。Go 相对直连的 TCP 中位 RTT 增量最高为 **{max(deltas):+.3f} ms**，{'达到' if max(deltas) <= 5 else '未达到'}测试局域网 5 毫秒目标。UDP 回显不能验证单向语音延迟。",
        "",
        "直连下载由测试端按两条相同速率的数据流定时发送。隧道由 V1 服务端按总预算限速。每档每种客户端一次负载测试，无法据此判断细微的延迟差异是否稳定。",
    ]
    return "\n".join(lines)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("throughput", type=Path)
    parser.add_argument("qos", type=Path)
    args = parser.parse_args()
    print(summarize(read(args.throughput), read(args.qos)))
