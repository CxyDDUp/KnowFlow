"""Check outputs of one clean acceptance run. Never call a provider or publish."""
import argparse
import json
import math
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from performance.report import validate
from review import grade

root = Path("bin")


def read(name):
    return json.loads((root / (name + ".json")).read_text())


def require(condition, message):
    if not condition:
        raise ValueError(message)


def local_checks(load):
    validate(load)
    for phase in ("first_pass", "repeat"):
        row = read("cold")[phase]
        require(row["n"] == 50 and 0 < row["p95_ms"] <= 500, phase)
    report = read("evaluation")
    evidence = report["evidence"]
    require(evidence["total"] == 60 and 54 <= evidence["hits"] <= 60, "Recall@5")
    require(report["withdrawn_blocked"] == report["stale_blocked"] == 10, "access checks")
    baseline = report["search"]["bm25"]
    for mode in ("bm25", "boost", "decay"):
        row = report["search"][mode]
        require(row["queries"] == 50 and 0 < row["p95_ms"] <= 500, mode)
        for metric in ("ndcg10", "recall10"):
            require(0 <= baseline[metric] <= row[metric] <= 1, mode + " " + metric)
    compare = read("compare")
    for mode in ("sync", "kafka"):
        row = compare[mode]
        require(row["n"] == 20 and 0 < row["visible"]["p95_ms"] <= 2000 and
                0 < row["notification"]["p95_ms"] <= 5000, mode)
    row = compare["publication"]
    require(row["n"] == 10 and all(0 < row[k]["p95_ms"] <= 10000 for k in ("feed", "search_replay")),
            "publication")
    for source, fields in [
        ("recovery", ["mysql_restart_read_write_s", "redis_restart_login_rebuild_s",
                      "kafka_restart_same_operation_s", "elasticsearch_restart_replay_s"]),
        ("cdc", ["worker_restart_s", "redrive_s", "cdc_restart_s"]),
    ]:
        timings = read(source)
        require(all(0 < timings[k] < math.inf for k in fields), source)
    require(read("observe")["trace_to_worker"] is True, "trace continuity")
    print("PASS: load, search, evidence recall, permission, visibility, recovery and traces")


def private_checks():
    rows = [json.loads(line) for line in (root / "review.jsonl").read_text().splitlines()]
    score = grade(rows)
    print("Model review", score)
    require(score["passed"], "human review thresholds")
    require(all(type(r["cost"]) in (int, float) and 0 <= r["cost"] < math.inf for r in rows),
            "missing billed costs")
    revision = subprocess.check_output(["git", "rev-parse", "HEAD"], text=True).strip()
    require((root / "oss-verified").read_text().strip() == revision, "missing matching OSS run")
    samples = read("full-samples")
    require(len(samples) >= 20, "insufficient CDC observations")
    for metric, limit in (("like_ms", 2000), ("notification_ms", 5000), ("feed_ms", 10000), ("search_ms", 10000)):
        values = sorted(r[metric] for r in samples)
        require(values[0] >= 0 and values[math.ceil(len(values)*.95)-1] <= limit, metric)
    print("PASS: external evidence checked. Review the remaining release checklist manually.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--local-only", action="store_true", help="skip private evidence in unprivileged CI")
    parser.add_argument("--load", nargs="+", default=["bin/load.json"], help="full load JSON or separate runs")
    args = parser.parse_args()
    try:
        local_checks([r for file in args.load for r in json.loads(Path(file).read_text())])
        if args.local_only:
            print("External evidence not checked. This is not a release.")
        else:
            private_checks()
    except (ValueError, KeyError, OSError, TypeError) as err:
        raise SystemExit("BLOCKED: " + str(err))
