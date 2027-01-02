"""Explicit, separately authorized model capture and human grading."""
import json
import os
from pathlib import Path
import subprocess
import time
import urllib.request
import urllib.error

from accounts_test import login

output = Path("bin/review.jsonl")


def request_answer(addr, token, article, question, key):
    body = dict(version=1, operation_id=key, question=question)
    req = urllib.request.Request(f"http://{addr}/api/v1/me/articles/{article}/ask",
        data=json.dumps(body).encode(),
        headers={"Authorization":"Bearer "+token,"Content-Type":"application/json"})
    start = time.monotonic()
    elapsed = lambda: round(1000*(time.monotonic()-start))
    record = dict(question=question, first_ms=None, answer="", citations=[], usage=None,
                  cost=None, state="interrupted", correct=None, supported=None, reason="")
    try:
        with urllib.request.urlopen(req, timeout=40) as response:
            event = ""
            for raw in response:
                line = raw.decode().strip()
                if line.startswith("event:"):
                    event = line[6:].strip()
                elif line.startswith("data:"):
                    data = json.loads(line[5:])
                    if event=="sources":
                        record["citations"]=data["citations"]
                    elif event=="delta":
                        if record["first_ms"] is None and data["text"].strip():
                            record["first_ms"]=elapsed()
                        record["answer"]+=data["text"]
                    elif event=="done":
                        record.update(state="done", usage=data["usage"])
    except urllib.error.HTTPError as exc:
        record["state"]=json.load(exc)["error"]
    except TimeoutError:
        record["state"]="timeout"
    except OSError:
        record["state"]="connection_error"
    return dict(record, complete_ms=elapsed())


def capture(docs, env):
    from mysql_test import address, until, request, register
    if not os.environ.get("DEEPSEEK_API_KEY") or int(env.get("KNOWFLOW_AI_DAILY_TOKENS","0"))<=0:
        raise ValueError("explicit provider and budget required")
    addr = address()
    api = subprocess.Popen(["bin/api"],env={**env,"KNOWFLOW_HTTP_ADDR":addr,
        "DEEPSEEK_API_KEY":os.environ["DEEPSEEK_API_KEY"]})
    try:
        until(lambda: request(addr,"/readyz")[0]==200)
        with output.open("x") as log:
            for i, doc in enumerate(docs):
                name = "eval-reader-"+str(i)
                assert register(addr,name)[0]==201
                token = login(addr,name)[0]
                for j,q in enumerate([f[2] for f in doc["facts"]]+doc["negative"]):
                    row = request_answer(addr, token, doc["id"], q, f"eval-{i}-{j}")
                    row.update(title=doc["title"],model=env.get("KNOWFLOW_DEEPSEEK_MODEL","deepseek-flash"))
                    print(json.dumps(row,ensure_ascii=False),file=log,flush=True)
                    if row["state"]=="quota_exhausted":
                        raise RuntimeError("budget exhausted")
    finally:
        api.terminate()
        api.wait(timeout=15)


def grade(rows):
    from evaluate import corpus
    expected = [(doc["title"],q,answerable) for doc in corpus("corpus")
        for answerable,qs in [(True,[f[2] for f in doc["facts"]]),(False,doc["negative"])] for q in qs]
    if len(rows)!=len(expected) or len(rows)!=80:
        raise ValueError("incomplete capture")
    correct = refusals = supported = total = 0
    for row,(title,q,answerable) in zip(rows,expected):
        n = len(row["citations"])
        if (row["title"]!=title or row["question"]!=q or not row["reason"].strip()
            or type(row["correct"]) is not bool or type(row["supported"]) is not int
            or not 0<=row["supported"]<=n):
            raise ValueError("missing review or unexpected sample: "+q)
        total+=n
        supported+=row["supported"]
        if row["state"]=="done" and row["correct"]:
            if answerable and n and row["supported"]==n:
                correct+=1
            if not answerable and not n and row["answer"]=="本文没有提供这一信息。":
                refusals+=1
    precision=supported/total if total else 0
    return dict(correct=correct,refusals=refusals,citation_precision=precision,
                passed=correct>=51 and refusals>=19 and precision>=.95)


if __name__=="__main__":
    report = grade([json.loads(line) for line in output.read_text().splitlines()])
    print(report)
    raise SystemExit(0 if report["passed"] else 1)
