"""Disrupt only the local Compose observation demo. Restore its API in all cases."""
import json
from pathlib import Path
import subprocess as sp
import time

stack = ["./deploy/stack.sh", "observe"]


def wait_for(expected, deadline):
    start = time.monotonic()
    while time.monotonic() - start < deadline:
        raw = sp.check_output(stack + ["exec", "-T", "prometheus", "wget", "-qO-",
                                       "http://localhost:9090/api/v1/rules"], timeout=10)
        states = [rule["state"] for group in json.loads(raw)["data"]["groups"]
                  for rule in group["rules"] if rule["name"] == "ProcessUnavailable"]
        if states == [expected]:
            return round(time.monotonic() - start, 2)
        time.sleep(4)
    raise RuntimeError("ProcessUnavailable did not reach " + expected)


if __name__ == "__main__":
    wait_for("inactive", 40)
    try:
        sp.run(stack + ["stop", "api"], check=True, timeout=55)
        fired = wait_for("firing", 145)
    finally:
        sp.run(stack + ["start", "api"], check=True, timeout=55)
    recovered = wait_for("inactive", 75)
    report = dict(alert="ProcessUnavailable", fire_s=fired, clear_s=recovered)
    Path("bin").mkdir(exist_ok=True)
    Path("bin/alarm.json").write_text(json.dumps(report, indent=2)+"\n")
    print("PASS", report)
