"""Probe only the local HTTPS demo, using its disposable accounts."""
import argparse
import hashlib
import json
from pathlib import Path
import secrets
import subprocess
import sys
import time
from urllib.error import HTTPError
from urllib.parse import quote, urlparse
from urllib.request import Request, urlopen
from demo import base, call, context

sys.path.insert(0, "scripts")
from media_test import png


def wait_for(probe, seconds=45):
    end = time.monotonic() + seconds
    while time.monotonic() < end:
        if probe():
            return
        time.sleep(.1)
    raise RuntimeError("did not observe " + probe.__name__)


def token(name):
    return call("auth/login", dict(username=name, password=Path(".local/demo-password").read_text()))["access_token"]


def media(owner):
    data = png()
    draft = call("me/articles", dict(operation_id="media-check", content={}), owner)
    spec = dict(mime="image/png", size=len(data), sha256=hashlib.sha256(data).hexdigest())
    ticket = call("me/articles/" + draft["id"] + "/uploads", spec, owner)
    assert urlparse(ticket["upload_url"]).netloc == "127.0.0.1:9000"
    put = Request(ticket["upload_url"], method="PUT", data=data, headers={"Content-Type": spec["mime"]})
    with urlopen(put, timeout=8) as r:
        assert r.status == 200
    path = "media/" + ticket["id"]
    call("me/" + path + "/complete", {}, owner)
    req = Request(base + "me/" + path, headers={"Authorization": "Bearer " + owner})
    with urlopen(req, context=context, timeout=8) as r:
        assert r.read() == data
    try:
        call(path)
        raise AssertionError("draft attachment was public")
    except HTTPError as err:
        assert err.code == 404
    print("PASS: presigned PUT, immutable download, anonymous draft denial")


def events(owner, reader, search):
    key = "check-" + secrets.token_hex(6)
    title = "流水线验证 " + key
    content = dict(title=title, markdown="用于验证事件投递与撤回。")
    aid = call("me/articles", dict(operation_id=key, content=content), owner)["id"]
    path = "me/articles/" + aid
    start = time.monotonic()
    elapsed = lambda: round(1000 * (time.monotonic() - start))
    call(path + "/publish", dict(operation_id="publish", revision=1), owner)
    try:
        wait_for(lambda: any(row["id"] == aid for row in call("feed/latest")["items"]))
        timing = {"feed_ms": elapsed()}
        if search:
            query = "search?q=" + quote(title)
            wait_for(lambda: any(row["id"] == aid for row in call(query)["items"]))
            timing["search_ms"] = elapsed()
        req = Request(base + path + "/reactions/like", method="PUT",
                      data=json.dumps(dict(operation_id=key, active=True)).encode(),
                      headers={"Authorization":"Bearer " + reader, "Content-Type":"application/json"})
        start = time.monotonic()
        with urlopen(req, context=context, timeout=8) as r:
            assert r.status == 202
        wait_for(lambda: call("me/operations/" + key, token=reader)["status"] == "applied")
        assert call(path + "/reactions", token=reader)["liked"]
        timing["like_ms"] = elapsed()
        def notified():
            rows = call("me/notifications", token=owner)["items"]
            hits = [r for r in rows if r["kind"] == "like" and r.get("article_id") == aid]
            assert len(hits) <= 1
            return len(hits) == 1
        wait_for(notified)
        timing["notification_ms"] = elapsed()
    finally:
        call(path + "/withdraw", dict(operation_id="hide", revision=2), owner)
    if search:
        assert all(row["id"] != aid for row in call(query)["items"])
    print("PASS: publication, Kafka reaction, CDC notification, withdrawal", timing, flush=True)
    return timing


def monitoring(group):
    cmd = ["./deploy/stack.sh", group, "exec", "-T", "prometheus", "wget", "-qO-",
           "http://localhost:9090/api/v1/targets"]
    def healthy():
        targets = json.loads(subprocess.check_output(cmd, timeout=8))["data"]["activeTargets"]
        return len(targets) == (7 if group == "full" else 1) and all(t["health"] == "up" for t in targets)
    wait_for(healthy, 90)
    with urlopen("http://127.0.0.1:3000/api/health", timeout=5) as response:
        assert json.load(response)["database"] == "ok"
    print("PASS: Prometheus targets and Grafana health")


def reconcile():
    stack = ["./deploy/stack.sh", "full", "exec", "-T"]
    sql = """SELECT (SELECT COUNT(*) FROM outbox),
             (SELECT COUNT(*) FROM event_receipts WHERE consumer IN ('notifications','feed','counts','search','knowledge')),
             (SELECT COUNT(*) FROM dead_letters WHERE resolved_at IS NULL),
             (SELECT COUNT(*) FROM reaction_ops WHERE status IN ('queued','unconfirmed')),
             (SELECT COUNT(*) FROM (SELECT event_id,recipient FROM notifications GROUP BY event_id,recipient HAVING COUNT(*)>1) duplicates);"""
    def caught_up():
        raw = subprocess.check_output(stack + ["mysql", "sh", "-ec",
              'MYSQL_PWD="$MYSQL_PASSWORD" mysql -uknowflow -N knowflow'], input=sql, text=True, timeout=12)
        events, receipts, dead, pending, duplicates = map(int, raw.split())
        if events and receipts == 5 * events and dead == pending == duplicates == 0:
            print("PASS: events", events, "receipts", receipts, "no unresolved dead letters, pending reactions or duplicate notifications")
            return True
        time.sleep(1)
        return False
    wait_for(caught_up, 75)
    out = subprocess.check_output(stack + ["api", "/app/reconcile", "-operator", "demo-verification"],
                                  timeout=90, text=True)
    print(out.strip())
    assert "differences=0" in out


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("group", choices=["base", "media", "events", "search", "observe", "full"])
    parser.add_argument("--samples", type=int, default=1, choices=range(1, 31))
    args = parser.parse_args()
    owner = token("林舟")
    if args.group in ("media", "full"):
        media(owner)
    if args.group in ("observe", "full"):
        monitoring(args.group)
    if args.group in ("events", "search", "full"):
        reader = token("小雨")
        samples = [events(owner, reader, args.group != "events") for _ in range(args.samples)]
        if args.group == "full":
            reconcile()
        Path("bin").mkdir(exist_ok=True)
        Path("bin/" + args.group + "-samples.json").write_text(json.dumps(samples, indent=2) + "\n")
    assert call("feed/latest")["items"]
    print("PASS: local HTTPS demo", args.group)
