"""Rebuild the public WAN results from the three aggregate JSONL files."""

import argparse
import math
from pathlib import Path
from statistics import median

from r5_report import read, require, throughput_medians

NAMES = {"direct": "直连", "java": "Java Alpha", "go": "Go 核心"}


def validate(qos, direct):
    order = [(1, 12), (1, 32), (2, 32), (2, 12)]
    require(
        [(r["pair"], r["budget_mbps"], r["client"]) for r in qos]
        == [
            (n, b, impl)
            for n, b in order
            for impl in (("java", "go") if n == 1 else ("go", "java"))
        ],
        "隧道测试缺失或顺序错误",
    )
    require(
        [(r["pair"], r["budget_mbps"], r["client"]) for r in direct]
        == [(n, b, "direct") for n, b in order],
        "直连对照缺失或顺序错误",
    )
    for r in qos + direct:
        target = r["budget_mbps"] * 1250000
        if r["client"] == "direct":
            require(
                9.8 <= r["sample_seconds"] <= 12
                and r["expected_bytes"] == target
                and 0 < r["bulk_bytes"] <= target
                and math.isclose(
                    r["bulk_bytes"] * 8 / 1e6 / r["sample_seconds"],
                    r["bulk_mbps"],
                    abs_tol=0.002,
                ),
                "直连采样时长或字节数不符",
            )
        else:
            require(r["bulk_bytes"] == target, "隧道下载长度不符")
        require(
            r["probe_overlap"] and r["bulk_mbps"] > 0,
            "下载未覆盖回显",
        )
        for state in ("idle", "loaded"):
            for proto in ("tcp", "udp"):
                s = r[state][proto]
                require(
                    s["sent"] == 400
                    and 0 <= s["over_100_ms"] <= s["received"] <= 400
                    and s["received"] > 0
                    and 0 <= s["median_ms"] <= s["p95_ms"] <= s["max_ms"],
                    "回显统计不一致",
                )


def summarize(perf, qos, direct):
    validate(qos, direct)
    data = throughput_medians(perf)
    java, go = data["java"], data["go"]
    ratio = 100 * go["mbps"] / java["mbps"]
    lines = [
        "## 单流下载",
        "",
        f"Go 中位吞吐为同期 Java 的 **{ratio:.2f}%**，{'达到' if ratio >= 90 else '未达到'} 90% 目标。10 次传输共校验 {sum(r['received'] for r in perf):,} 字节。",
        "",
        "| 客户端 | 五轮吞吐 Mbps | 中位 Mbps | CPU 单核占比 | 启动 ms | 空闲 RSS MiB | 峰值 RSS MiB |",
        "|---|---|---:|---:|---:|---:|---:|",
    ]
    for name, values in data.items():
        rates = " / ".join(f"{r['mbps']:.2f}" for r in perf if r["client"] == name)
        lines.append(
            f"| {NAMES[name]} | {rates} | {values['mbps']:.2f} | {values['cpu_pct']:.2f}% | {values['start_ms']:.2f} | {values['idle_mib']:.2f} | {values['peak_mib']:.2f} |"
        )
    lines.extend(
        [
            "",
            "除五轮吞吐明细外，表中各项取五轮中位数。启动计时从创建进程到客户端报告就绪。CPU 取下载期间进程用户态和内核态用时之和除以实际传输时间，100% 对应一个逻辑核。空闲和峰值取自 Linux 的 VmRSS 与 VmHWM。",
            "",
            "## 游戏与语音模拟",
            "",
            "每个格子的三项依次为 P50 / P95 / 最大 RTT，单位为毫秒。最后两列为本轮空闲和下载合计，按 TCP / UDP 列出次数。原始记录分别保留两种状态。",
            "",
            "| 预算 Mbps | 轮次 | 客户端 | 下载 Mbps | TCP 空闲 | TCP 下载中 | UDP 空闲 | UDP 下载中 | 超过 100 ms | 缺失 |",
            "|---:|---:|---|---:|---|---|---|---|---:|---:|",
        ]
    )
    rows = qos + direct
    for row in sorted(
        rows,
        key=lambda r: (r["budget_mbps"], r["pair"], list(NAMES).index(r["client"])),
    ):
        cells = []
        slow = []
        lost = []
        for proto in ("tcp", "udp"):
            stats = [row[m][proto] for m in ("idle", "loaded")]
            for s in stats:
                cells.append(
                    " / ".join(f"{s[k]:.2f}" for k in ("median_ms", "p95_ms", "max_ms"))
                )
            slow.append(str(sum(s["over_100_ms"] for s in stats)))
            lost.append(str(sum(s["sent"] - s["received"] for s in stats)))
        lines.append(
            f"| {row['budget_mbps']} | {row['pair']} | {NAMES[row['client']]} | {row['bulk_mbps']:.2f} | "
            + " | ".join(cells + [" / ".join(slow), " / ".join(lost)])
            + " |"
        )
    lines += [
        "",
        "| 路径 | 有效回显 / 计划 | 发送报错 | 超过 100 ms | 最慢 RTT ms |",
        "|---|---:|---:|---:|---:|",
    ]
    for impl, label in NAMES.items():
        stats = [
            r[mode][proto]
            for r in rows
            if r["client"] == impl
            for mode in ("idle", "loaded")
            for proto in ("tcp", "udp")
        ]
        lines.append(
            f"| {label} | {sum(s['received'] for s in stats):,} / {sum(s['sent'] for s in stats):,} | {sum(s.get('send_errors', 0) for s in stats)} | {sum(s['over_100_ms'] for s in stats)} | {max(s['max_ms'] for s in stats):.2f} |"
        )
    lines += [
        "",
        "### 游戏 RTT 与直连对照",
        "",
        "每个条件先取两轮 TCP 中位数的平均值，再与相同预算的直连相减。直连在隧道测试后另测，实际下载速率不同，负载行只作观察。发送报错包含在缺失数中。",
        "",
        "| 预算 Mbps | 状态 | 直连 ms | Java 增量 ms | Go 增量 ms |",
        "|---:|---|---:|---:|---:|",
    ]
    for rate in (12, 32):
        for mode in ("idle", "loaded"):
            d, j, g = [
                median(
                    r[mode]["tcp"]["median_ms"]
                    for r in rows
                    if r["budget_mbps"] == rate and r["client"] == name
                )
                for name in NAMES
            ]
            lines.append(
                f"| {rate} | {'空闲' if mode == 'idle' else '下载中'} | {d:.3f} | {j - d:+.3f} | {g - d:+.3f} |"
            )
    return "\n".join(lines)


if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    for name in ("perf", "qos", "direct"):
        ap.add_argument(name, type=Path)
    args = ap.parse_args()
    print(summarize(read(args.perf), read(args.qos), read(args.direct)))
