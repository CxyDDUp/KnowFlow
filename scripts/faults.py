"""Recovery clocks start at the recovery action and stop on business assertions."""
import json
import os
from pathlib import Path
import shutil
import subprocess as sp
import time
import urllib.parse
import urllib.request
from accounts_test import call, login
from comments_test import publish

times={}


def record(key,begin):
    times[key]=round(time.monotonic()-begin,3)
    print("PASS: recovery",key,times[key],"seconds")
    Path("bin/recovery.json").write_text(json.dumps(times,indent=2)+"\n")


def recover_search(root,env,addr,sql,start,until):
    author=login(addr)[0]
    first=publish(addr,author,"中断期间可见的正文")
    stale=publish(addr,author,"已撤销的故障样本")
    assert call(addr,"articles/"+first)[0]==200
    assert call(addr,"me/articles/"+stale+"/withdraw","POST",dict(operation_id="hide",revision=2),author)[0]==200
    lo,hi=sql(f"SELECT MIN(id),MAX(id) FROM knowflow_test.outbox WHERE aggregatetype='article' AND aggregateid IN ({first},{stale})").split()
    home=Path(os.getenv("ES_HOME","bin/elastic/elasticsearch-8.19.3")).resolve()
    begin=time.monotonic()
    es=start([home/"bin/elasticsearch"],{**os.environ,"ES_PATH_CONF":str(root/"es-config"),
             "ES_JAVA_OPTS":"-Xms512m -Xmx512m -Xlog:disable","ES_TMPDIR":str(root/"es-tmp")})
    endpoint=env["KNOWFLOW_ES_URL"]
    until(lambda:urllib.request.urlopen(endpoint+"/_cluster/health?wait_for_status=yellow",timeout=3).status==200,80)
    for consumer in ("search","knowledge"):
        sp.run(["bin/worker","-role","replay","-consumer",consumer,"-from",lo,"-to",hi,
                "-operator","recovery"],env=env,timeout=35,check=True)
    with urllib.request.urlopen(urllib.request.Request(endpoint+"/knowflow-articles/_refresh",method="POST")):
        pass
    def ids(q):
        status,page,_=call(addr,"search?q="+urllib.parse.quote(q))
        assert status==200
        return {x["id"] for x in page["items"]}
    assert first in ids("中断期间") and stale not in ids("故障样本")
    assert call(addr,"articles/"+stale+"/summary")[0]==404
    assert call(addr,"articles/"+first+"/summary")[1]["indexed"]
    record("elasticsearch_restart_replay_s",begin)
    es.terminate()
    es.wait(timeout=40)


def recover_kafka(root,env,addr,start,until,stop,sql):
    aid=sql("SELECT id FROM knowflow_test.articles WHERE state='published' AND draft->>'$.title'='reactions'")
    reader=login(addr,"Alice")[0]
    begin=time.monotonic()
    broker=start([shutil.which("kafka-server-start") or "kafka-server-start.sh",root/"broker.properties"],
                 {**os.environ,"LOG_DIR":str(root/"logs"),"KAFKA_HEAP_OPTS":"-Xms128m -Xmx384m"})
    worker=start(["bin/worker"],env)
    path=f"me/articles/{aid}/reactions"
    def operation(key,active):
        payload=dict(operation_id=key,active=active)
        until(lambda:call(addr,path+"/like","PUT",payload,reader)[0]==202,45)
        until(lambda:call(addr,"me/operations/"+key,token=reader)[1]["status"]=="applied",45)
        assert call(addr,path,token=reader)[1]["liked"]==active
    operation("offline-like",False)
    record("kafka_restart_same_operation_s",begin)
    operation("after-recovery",True)
    assert call(addr,path,token=reader)[1]["likes"]==1
    stop(worker)
    broker.terminate()
    broker.wait(timeout=30)
