"""Local single-node Elasticsearch, with all listeners limited to loopback."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import urllib.request


def start_search(root,env,start,address,until):
    home=Path(os.getenv("ES_HOME","bin/elastic/elasticsearch-8.19.3")).resolve()
    config=root/"es-config"
    shutil.copytree(home/"config",config)
    http,transport=address(),address()
    (config/"elasticsearch.yml").write_text(f"""cluster.name: knowflow-test
network.host: 127.0.0.1
http.port: {http.split(':')[1]}
transport.port: {transport.split(':')[1]}
discovery.type: single-node
xpack.security.enabled: false
xpack.security.autoconfiguration.enabled: false
xpack.ml.enabled: false
ingest.geoip.downloader.enabled: false
path.data: {root}/es-data
path.logs: {root}/es-logs
""")
    endpoint="http://"+http
    (root/"es-tmp").mkdir()
    proc=start([home/"bin/elasticsearch"],{**os.environ,"ES_PATH_CONF":str(config),
                       "ES_JAVA_OPTS":"-Xms512m -Xmx512m -Xlog:disable","ES_TMPDIR":str(root/"es-tmp")})
    def ready():
        if proc.poll() is not None:
            raise AssertionError("Elasticsearch exited")
        with urllib.request.urlopen(endpoint,timeout=2) as response:
            return response.status==200
    until(ready,70)
    env.update(KNOWFLOW_ES_URL=endpoint)
    return proc


if __name__=="__main__":
    from mysql_test import address,until
    with tempfile.TemporaryDirectory(prefix="kf-search-",dir="/tmp") as folder:
        root=Path(folder)
        children=[]
        def start(args,env):
            with (root/"startup.log").open("wb") as log:
                child=subprocess.Popen(args,env=env,stdout=log,stderr=subprocess.STDOUT)
            children.append(child)
            return child
        try:
            start_search(root,{},start,address,until)
            print("PASS: Elasticsearch ready")
        except Exception:
            print((root/"startup.log").read_text()[-1500:])
            raise
        finally:
            for p in children:
                if p.poll() is None:
                    p.terminate()
                    p.wait(timeout=30)


def check_search(addr,env,sql):
    from accounts_test import call,login
    from comments_test import publish
    from urllib.parse import urlencode
    token=login(addr)[0]
    def build():
        subprocess.run(["bin/index"],env=env,check=True,timeout=45)
    def query(text="数据库",suggest=False,**params):
        return call(addr,("search/suggest" if suggest else "search")+"?"+urlencode(dict(q=text,**params)))[:2]
    ids=[]
    for i in range(23):
        data={"title":"数据库并发事务 "+str(i),"tags":["并发","Go"],
              "markdown":"事务隔离级别和一致性读。<script>bad()</script>"}
        aid=call(addr,"me/articles","POST",{"operation_id":"db-%d"%i,"content":data},token)[1]["id"]
        assert call(addr,"me/articles/"+aid+"/publish","POST",{"operation_id":"publish","revision":1},token)[0]==200
        ids.append(aid)
    build()
    status,page=query(tag="并发")
    assert status==200 and len(page["items"])==20,(status,list(page))
    assert "<mark>" in str(page["items"][0]["highlight"])
    assert "<script>" not in str(page)
    assert query(tag="其他")[1]["items"]==[]
    assert query(text="不同",cursor=page["next"])[0]==400
    candidates={x["id"] for x in page["items"]}
    missing=next(x for x in ids if x not in candidates)
    assert call(addr,"me/articles/"+missing+"/withdraw","POST",{"operation_id":"hide","revision":2},token)[0]==200
    status,rest=query(tag="并发",cursor=page["next"])
    assert status==200 and len(rest["items"])==2,(status,list(rest))
    assert all(x["id"] not in candidates and x["id"]!=missing for x in rest["items"])
    for rank in ["bm25","boost","decay","hot"]:
        status,body=query(rank=rank)
        assert status==200 and all(x["id"]!=missing for x in body["items"]),rank
    assert query("数据库",True)[1]["items"]
    assert query("隔离级别")[1]["items"]
    assert query("没有这种关键词XYZ")[1]["items"]==[]
    build()
    assert sql("SELECT COUNT(*) FROM knowflow_test.index_builds WHERE completed_at IS NOT NULL")== "2"
    new=publish(addr,token,"索引增量更新")
    last=sql("SELECT MAX(id) FROM knowflow_test.outbox WHERE aggregateid='"+new+"'")
    subprocess.run(["bin/worker","-role","replay","-consumer","search","-from",last,"-to",last,
                    "-operator","integration"],env=env,check=True)
    with urllib.request.urlopen(urllib.request.Request(env["KNOWFLOW_ES_URL"]+"/knowflow-articles/_refresh",method="POST")):
        pass
    assert query("索引增量")[1]["items"][0]["id"]==new
    print("PASS: Elasticsearch CJK, escaped highlights, filtered PIT, stale hits suppressed, alias rebuild, incremental updates and ranking modes")
    summary_path="articles/"+new+"/summary"
    assert call(addr,summary_path)[1]["reason"]=="provider_disabled"
    subprocess.run(["bin/worker","-role","replay","-consumer","knowledge","-from",last,"-to",last,
                    "-operator","integration"],env=env,check=True,timeout=30)
    summary=call(addr,summary_path)[1]
    assert summary["indexed"] and summary["state"]=="unavailable" and "summary" not in summary
    assert sql("SELECT COUNT(*) FROM knowflow_test.model_usage")=="0"
    ask="me/articles/"+new+"/ask"
    q={"question":"文章讲了什么？","operation_id":"ask-1","version":1}
    assert call(addr,ask,"POST",q)[0]==401
    assert call(addr,ask,"POST",q,token)[0]==503
    assert call(addr,ask,"POST",{**q,"version":2},token)[0]==409
    subprocess.run(["go","test","-count=1","-run","TestRetrieval","./internal/knowledge"],
                   env={**env,"KF_TEST_ARTICLE":new},check=True,timeout=60)
    assert call(addr,"me/answers/900001",token=token)[0]==200
    assert call(addr,"me/articles/"+new+"/withdraw","POST",{"operation_id":"hide","revision":2},token)[0]==200
    assert call(addr,summary_path)[0]==404
    assert call(addr,"me/answers/900001",token=token)[0]==404
    assert call(addr,ask,"POST",q,token)[0]==404
    print("PASS: hybrid retrieval, fake model, private history, operation retry, cancellation and withdrawn sources")
    print("PASS: version-bound chunk index, disabled provider and withdrawal without model calls")
