"""Validate full k6 runs and render per-trial data. Never pool percentiles."""
import json
from pathlib import Path
import sys


def validate(trials):
    expected = {("on", 2, users, trial) for users in (10, 50, 100) for trial in (1, 2, 3)}
    expected.update({("on", 1, 50, 1), ("off", 1, 50, 1)})
    for row in trials:
        key = tuple(row[k] for k in ("cache", "instances", "vus", "trial"))
        if key not in expected:
            raise ValueError(f"duplicate or unexpected trial {key}")
        expected.remove(key)
        m = row["metrics"]
        count = m["http_reqs"]["count"]
        if not (row["seconds"] == 300 and row["passed"] and count > 0
                and sum(m[route]["count"] for route in ("detail","feed","search")) == count
                and m["unexpected"]["rate"] < .01 and m["completed"]["count"] > .99 * count
                and m["search"]["p(95)"] <= 500
                and all(m[r]["p(95)"] <= 300 and m[r]["p(99)"] <= 800 for r in ("detail","feed"))):
            raise ValueError(f"incomplete or failed trial {key}")
    if expected:
        raise ValueError(f"missing trials {sorted(expected)}")


def render(trials):
    validate(trials)
    print("# 各轮稳态结果\n")
    print("耗时按 P50 / P95 / P99 列出，单位为毫秒。负载为虚拟用户数与轮次。\n")
    print("| 实例、缓存、负载 | 完成 / 请求 | 完成 / 请求 QPS | 详情 | Feed | 搜索 | 错误率 | 429 |")
    print("| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |")
    def name(r):
        return f'{r["instances"]} · {r["cache"]} · {r["vus"]} × {r["trial"]}'
    for r in trials:
        m = r["metrics"]
        lat = [" / ".join(f"{m[route][k]:.2f}" for k in ("med","p(95)","p(99)"))
               for route in ("detail","feed","search")]
        a, b = m["completed"], m["http_reqs"]
        print(f'| {name(r)} | {a["count"]} / {b["count"]} | {a["rate"]:.2f} / {b["rate"]:.2f} | '
              f'{" | ".join(lat)} | {m["unexpected"]["rate"]:.3%} | {m["rate_limited"]["count"]} |')
    print("\nCPU 为 API 各实例之和与压测端的 CPU 秒。RSS 为 API 期末合计。SQL 按语句数，写入合并增删改。积压含预热及同一库之前的轮次。\n")
    print("| 实例、缓存、负载 | 详情命中 | SQL 读 / 写 | CPU 服务 / k6 | RSS MiB | 待处理访问事件 |")
    print("| --- | ---: | ---: | ---: | ---: | ---: |")
    for r in trials:
        d, m = r["deltas"], r["metrics"]
        hit = d.get('knowflow_detail_reads_total{result="hit"}', 0)
        ratio = f'{hit / m["detail"]["count"]:.2%}' if r["cache"] == "on" else "关闭"
        writes = sum(d[k] for k in ("Com_insert","Com_update","Com_delete"))
        print(f'| {name(r)} | {ratio} | {d["Com_select"]} / {writes} | '
              f'{d["process_cpu_seconds_total"]:.2f} / {m["driver_cpu_s"]:.2f} | '
              f'{d["rss_end_bytes"]/2**20:.1f} | {r["unprojected_views"]} |')


if __name__ == "__main__":
    paths = sys.argv[1:] or ["performance/single.json", "performance/dual.json"]
    render([r for path in paths for r in json.loads(Path(path).read_text())])
