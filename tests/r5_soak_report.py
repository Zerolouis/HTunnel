"""Validate sustained transfer checkpoints and print an appendable Markdown section."""

import sys
from pathlib import Path

from r5_report import read, require


def summarize(path):
    data = read(path)
    require(
        len(data) == 32 and data[-1].get("done") is True,
        "需要完整 30 分钟的测试和清理结果",
    )
    rows = data[:-1]
    stats = data[-1]
    for row, seconds in zip(rows, [1, *range(60, 1801, 60)], strict=True):
        require(
            row["received"] == 1500000 * seconds and abs(row["elapsed"] - seconds) < 5,
            "采样进度或时间不符",
        )
        require(
            row["generations"] == rows[0]["generations"]
            and set(row["generations"]) == {"game", "voice", "bulk"},
            "连接有变化",
        )
    last = rows[-1]
    require(
        abs(last["received"] * 8 / 1e6 / last["elapsed"] - stats["mbps"]) < 0.002,
        "速率校验失败",
    )
    require(min(stats[k]["received"] for k in ("tcp", "udp")) >= 7200, "回显数量不足")
    lines = [
        "## 测试局域网持续传输",
        "",
        "[原始采样](results/"
        + path.name
        + ") · [复算脚本](../tests/r5_soak_report.py)",
        "",
        f"独立临时端口实测 {last['elapsed']:.3f} 秒，校验 {last['received']:,} 字节，平均 {stats['mbps']:.3f} Mbps。按 20 毫秒发送一个带序号的 30,000 字节块，连续两个完整块之间最大间隔 {last['max_gap_ms']:.3f} 毫秒，超过 1 秒的间隔 {last['over_1s']} 次。",
        "",
        f"游戏 TCP 收到 {stats['tcp']['received']:,} 个回显，最慢 {stats['tcp']['max_ms']:.3f} 毫秒。语音 UDP 收到 {stats['udp']['received']:,} 个回显，最慢 {stats['udp']['max_ms']:.3f} 毫秒。两种回显使用约 200 毫秒间隔。三条连接的代数均未改变，后台退出且临时监听已释放。",
        "",
        "| 时间（分钟） | 累计 MB | 后台工作集 MiB | 句柄数 |",
        "|---:|---:|---:|---:|",
    ]
    for minute in (1, 5, 10, 15, 20, 25, 30):
        r = rows[minute]
        lines.append(
            f"| {minute} | {r['received'] / 1e6:.0f} | {r['rss_mib']:.2f} | {r['handles']} |"
        )
    lines += [
        "",
        "数据来自 R4 Windows 后台和Ubuntu 上的回显及下载服务。该测试与玩家入口隔离，不能代替游戏进程的 8 小时挂机验收。",
    ]
    return "\n".join(lines)


if __name__ == "__main__":
    print(summarize(Path(sys.argv[1])))
