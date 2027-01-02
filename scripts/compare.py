"""Measure operation completion and end-to-end visibility on disposable fixtures."""
import json
import math
from pathlib import Path
import subprocess
import time
from urllib.parse import quote
from accounts_test import call,login
from comments_test import publish


def summarize(values):
    return {f"p{p}_ms":round(sorted(values)[math.ceil(len(values)*p/100)-1],2) for p in (50,95,99)}


def compare(a,b,env,start,stop,sql,until):
    actor,reader=login(a,"Alice")[0],login(b,"文")[0]
    report={}
    worker=start(["bin/worker"],env)
    try:
        for mode,api in [("sync",b),("kafka",a)]:
            accepted,applied,notified=[],[],[]
            started=time.perf_counter()
            for i in range(20):
                title=f"互动基准{mode}{i}"
                article=publish(a,actor,title)
                path="me/articles/"+article+"/reactions"
                key=f"compare-{mode}-{i}"
                begin=time.perf_counter()
                result=call(api,path+"/like","PUT",dict(operation_id=key,active=True),reader)
                assert result[0]==202
                accepted.append(1000*(time.perf_counter()-begin))
                def visible():
                    return call(api,"me/operations/"+key,token=reader)[1]["status"]=="applied" and call(
                        api,path,token=reader)[1]["liked"]
                until(visible,25)
                applied.append(1000*(time.perf_counter()-begin))
                matches=[n for n in call(api,"me/notifications",token=actor)[1]["items"]
                         if n.get("article_id")==article and n["kind"]=="like"]
                assert len(matches)==1
                notified.append(1000*(time.perf_counter()-begin))
            report[mode]=dict(n=20,accepted=summarize(accepted),visible=summarize(applied),
                notification=summarize(notified),journeys_per_second=round(20/(time.perf_counter()-started),2))
        assert sql("SELECT COUNT(*) FROM knowflow_test.reaction_ops WHERE status IN ('queued','unconfirmed')")=="0"
    finally:
        stop(worker)
    feed,search=[],[]
    for i in range(10):
        word="发布探针"+str(i)
        begin=time.perf_counter()
        article=publish(a,actor,word)
        until(lambda:any(row["id"]==article for row in call(b,"feed/latest")[1]["items"]))
        feed.append(1000*(time.perf_counter()-begin))
        last=sql(f"SELECT MAX(id) FROM knowflow_test.outbox WHERE aggregateid='{article}' AND aggregatetype='article'")
        subprocess.run(["bin/worker","-role","replay","-consumer","search","-from",last,"-to",last,
                    "-operator","visibility"],env=env,check=True)
        until(lambda:any(row["id"]==article for row in call(a,"search?q="+quote(word))[1]["items"]))
        search.append(1000*(time.perf_counter()-begin))
    report["publication"]=dict(n=10,feed=summarize(feed),search_replay=summarize(search))
    Path("bin/compare.json").write_text(json.dumps(report,indent=2)+"\n")
    print("PASS: visibility probes",report)
    for mode in ("sync","kafka"):
        assert report[mode]["visible"]["p95_ms"]<=2000 and report[mode]["notification"]["p95_ms"]<=5000
    assert max(report["publication"][k]["p95_ms"] for k in ("feed","search_replay"))<=10000
