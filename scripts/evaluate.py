"""Run only inside the disposable mysql_test scenario."""
import json
import math
import os
from pathlib import Path
import subprocess
import time
from urllib.parse import urlencode

from accounts_test import call, login


def corpus(name):
    result = []
    for line in Path("evaluation", name+".txt").read_text().splitlines():
        if line.startswith("# "):
            title, queries = line[2:].split("|")
            result.append(dict(title=title, queries=queries.split(";"), facts=[]))
        elif line.startswith("?"):
            result[-1]["negative"] = line[1:].split("|")
        else:
            heading, paragraph, question, answer = line.split("|")
            result[-1]["facts"].append((heading, paragraph, question, answer))
    return result


def evaluate(root, addr, env, sql):
    dev = os.getenv("KF_EVAL") == "dev"
    docs = corpus("dev" if dev else "corpus")
    owner, reader, other = [login(addr, name)[0] for name in ("alice", "Alice", "文")]
    questions, labels, queries = [], [], []
    for i, doc in enumerate(docs):
        content = dict(title=doc["title"], tags=["评测样本"], markdown="\n".join(
            "# "+h+"\n"+p for h,p,_,_ in doc["facts"]))
        status, body, _ = call(addr, "me/articles", "POST",
            {"operation_id":"eval-"+str(i), "content":content}, owner)
        assert status == 201, body
        aid = doc["id"] = body["id"]
        assert call(addr, f"me/articles/{aid}/publish", "POST",
                    dict(operation_id="publish", revision=1), owner)[0] == 200
        queries.extend((aid,q) for q in doc["queries"])
        for n, (_,_,q,_) in enumerate(doc["facts"], 1):
            questions.append(dict(article=aid, question=q))
            labels.append(n)
    if not dev:
        assert len(docs)==10 and len(set(q for _,q in queries))==50 and len(labels)==60
        assert sum(len(d["negative"]) for d in docs)==20
    first,last=sql("SELECT MIN(id),MAX(id) FROM knowflow_test.outbox WHERE aggregateid IN ("+
                   ",".join(d["id"] for d in docs)+")").split()
    subprocess.run(["bin/index"], env=env, check=True)
    subprocess.run(["bin/worker","-role","replay","-consumer","knowledge","-from",first,
                    "-to",last,"-operator","evaluation"], env=env, check=True)
    path=root/"questions"
    path.write_text(json.dumps(questions))
    subprocess.run(["go","test","-count=1","-run","^TestEvaluation$","./internal/knowledge"],
                   env={**env,"KF_EVAL_INPUT":str(path)}, check=True)
    predictions=json.loads(Path(str(path)+".out").read_text())
    assert len(predictions)==len(labels)
    misses=[dict(question=q["question"], expected=n, retrieved=r)
            for q,n,r in zip(questions,labels,predictions) if n not in r[:5]]
    report=dict(evidence=dict(total=len(labels),hits=len(labels)-len(misses),misses=misses),
                search={}, generation=None)
    modes=["bm25","boost","decay"]
    results={mode:[] for mode in modes}
    for i,(aid,q) in enumerate(queries):
        for j in range(len(modes)):
            rank=modes[(i+j)%len(modes)]
            start=time.perf_counter()
            status, body, _ = call(addr,"search?"+urlencode(dict(q=q,tag="评测样本",rank=rank)))
            elapsed=(time.perf_counter()-start)*1000
            assert status==200, body
            ids=[row["id"] for row in body["items"][:10]]
            results[rank].append((q,ids.index(aid)+1 if aid in ids else None,elapsed))
    for mode, rows in results.items():
        count=len(rows)
        report["search"][mode]=dict(queries=count,
            ndcg10=round(sum(1/math.log2(r+1) for _,r,_ in rows if r)/count,5),
            recall10=sum(bool(r) for _,r,_ in rows)/count,
            p95_ms=round(sorted(t for _,_,t in rows)[math.ceil(.95*count)-1],2),
            below_first={q:r for q,r,_ in rows if r!=1})
    if os.getenv("KF_PAID_EVAL")=="1" and not dev:
        from review import capture
        capture(docs,env)
    for i,d in enumerate(docs):
        path="me/articles/"+d["id"]
        q=dict(question=d["facts"][0][2],version=1,operation_id=f"probe-{i}")
        assert call(addr,path+"/withdraw","POST",dict(revision=2,operation_id="hide"),owner)[0]==200
        assert call(addr,path+"/ask","POST",q,reader)[0]==404
        assert call(addr,path+"/restore","POST",dict(revision=3,source_version=1,operation_id="restore"),owner)[0]==200
        assert call(addr,path+"/ask","POST",q,other)[0]==409
    report.update(withdrawn_blocked=len(docs),stale_blocked=len(docs))
    Path("bin/evaluation.json").write_text(json.dumps(report,ensure_ascii=False,indent=2)+"\n")
    print("PASS: evaluation executed",report)
    assert len(misses)<=len(labels)*.1
    assert all(report["search"]["boost"][k]>=report["search"]["bm25"][k] for k in ("recall10","ndcg10"))
