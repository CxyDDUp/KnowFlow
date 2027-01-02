"""Run k6 only inside the mysql_test ephemeral scenario."""
import json
import os
from pathlib import Path
import resource
import secrets
import subprocess as sp
import time
import urllib.request
from urllib.parse import urlencode
from concurrent.futures import ThreadPoolExecutor
from evaluate import corpus


def seed(sql):
    sql("USE knowflow_test; CREATE TABLE numbers(n INT PRIMARY KEY); INSERT INTO numbers VALUES "+
        ",".join("(%d)"%i for i in range(1,1001)))
    sql("""USE knowflow_test;
    INSERT INTO users(id,username,nickname,created_at,updated_at)
    SELECT n,CONCAT('user',n),CONCAT('读者',n),UTC_TIMESTAMP(),UTC_TIMESTAMP() FROM numbers""")
    for offset in range(0,10000,1000):
        sql(f"""USE knowflow_test;
        INSERT INTO articles(id,author_id,create_key,create_digest,draft,revision,version,state,created_at,saved_at,published_at)
        SELECT n+{offset},n,'{offset}',UNHEX(SHA2(n,256)),
        JSON_OBJECT('title',CONCAT('知识文章 ',n+{offset}),'markdown',REPEAT('在数据库中查找文章。',80),'tags',JSON_ARRAY('技术'),'cover',''),
        2,1,'published',UTC_TIMESTAMP(),UTC_TIMESTAMP(),UTC_TIMESTAMP() FROM numbers""")
    docs=corpus("corpus")
    for i,doc in enumerate(docs,1):
        body=json.dumps(dict(title=doc["title"],markdown=" ".join(h+" "+p for h,p,_,_ in doc["facts"]),
                             tags=["评测样本"],cover=""),ensure_ascii=False)
        sql(f"UPDATE knowflow_test.articles SET draft=CONVERT(UNHEX('{body.encode().hex()}') USING utf8mb4) WHERE id={i}")
    sql("USE knowflow_test; INSERT INTO article_versions SELECT id,version,draft,published_at FROM articles")
    for offset in range(0,100,10):
        sql(f"""USE knowflow_test; INSERT INTO follows
        SELECT x.n,1+MOD(x.n+y.n+{offset}-1,1000),1,1,UTC_TIMESTAMP()
        FROM numbers x CROSS JOIN numbers y WHERE y.n<=10""")
    for t,n in [("users",1000),("articles",10000),("follows",100000)]:
        assert int(sql("SELECT count(*) FROM knowflow_test."+t))==n
    return [q for d in docs for q in d["queries"]]


def run_load(root,env,sql,start,stop,ready,address):
    from mysql_test import until
    words=seed(sql)
    sp.run(["bin/index"],env=env,check=True,timeout=600)
    if os.getenv("KF_LOAD")=="cold":
        from accounts_test import call
        from compare import summarize
        addr=address()
        api=start(["bin/api"],{**env,"KNOWFLOW_HTTP_ADDR":addr})
        ready(addr)
        samples={}
        for phase in ("first_pass","repeat"):
            times=[]
            for word in words:
                t=time.perf_counter()
                status,result,_=call(addr,"search?"+urlencode({"q":word}))
                times.append((time.perf_counter()-t)*1000)
                assert status==200 and result["items"],word
            samples[phase]=dict(n=len(words),first_ms=round(times[0],2),**summarize(times))
        stop(api)
        Path("bin/cold.json").write_text(json.dumps(samples,indent=2)+"\n")
        print("search after index build",samples)
        assert len(words)==50 and all(m["p95_ms"]<=500 for m in samples.values())
        return
    full=os.getenv("KF_LOAD")=="full"
    report=[]
    gate=True
    token=secrets.token_hex(32)
    def fetch(addr,path):
        req=urllib.request.Request("http://"+addr+path,headers={"Authorization":"Bearer "+token})
        for attempt in range(4):
            try:
                with urllib.request.urlopen(req,timeout=20) as resp:
                    return resp.read()
            except OSError:
                if attempt==3 or any(p.poll() is not None for p in procs):
                    raise
                time.sleep(.3)
    def stats():
        return dict((k,int(v)) for k,v in (line.split() for line in sql(
            "SHOW GLOBAL STATUS WHERE Variable_name IN ('Com_select','Com_insert','Com_update','Com_delete')").splitlines()))
    def snapshot():
        costs={}
        for addr in monitors:
            for line in fetch(addr,"/metrics").decode().splitlines():
                if line.startswith(("process_cpu_seconds_total ","process_resident_memory_bytes ","knowflow_detail_reads_total{","knowflow_feed_reads_total{")):
                    key,val=line.split()[:2]
                    costs[key]=costs.get(key,0)+float(val)
        return {**costs,**stats()}
    def load(seconds,users):
        raw=root/"k6.json"
        trial={**os.environ,"KF_VUS":str(users),"KF_DURATION":str(seconds)+"s",
               "KF_ADDRS":",".join(addrs),"KF_WORDS":json.dumps(words),
               "KF_REPORT":str(raw),"KF_PAUSE":"4" if full else "1.5","K6_NO_USAGE_REPORT":"true"}
        usage=resource.getrusage(resource.RUSAGE_CHILDREN)
        outcome=sp.run(["k6","run","--quiet","performance/read.js"],env=trial,timeout=seconds+60)
        if outcome.returncode not in (0,99):
            raise RuntimeError("k6 failed")
        final=resource.getrusage(resource.RUSAGE_CHILDREN)
        values=json.loads(raw.read_text())
        values["driver_cpu_s"]=round(final.ru_utime+final.ru_stime-usage.ru_utime-usage.ru_stime,4)
        return values,outcome.returncode==0
    # Resume long runs with independent, freshly seeded trials. Do not discard
    # earlier trials if a listener fails during warmup or profiling.
    modes=[("off",1),("on",1),("on",2)]
    if full and os.getenv("KF_DUAL_ONLY")=="1":
        modes=[("on",2)]
    for mode,instances in modes:
        procs,addrs,monitors=[],[],[]
        for _ in range(instances):
            addr,admin=address(),address()
            procs.append(start(["bin/api"],{**env,"KNOWFLOW_DETAIL_CACHE":mode,
                "KNOWFLOW_HTTP_ADDR":addr,"KNOWFLOW_ADMIN_ADDR":admin,"KNOWFLOW_ADMIN_TOKEN":token}))
            ready(addr)
            until(lambda: procs[-1].poll() is None and fetch(admin,"/metrics"))
            monitors.append(admin)
            addrs.append(addr)
        for users in ([50,10,100] if full and instances==2 else [50]):
            for trial in range(3 if full and instances==2 else 1):
                print("load",mode,instances,users,trial,flush=True)
                load(120 if full else 4,users)
                before=snapshot()
                with ThreadPoolExecutor(1) as pool:
                    profile=pool.submit(fetch,monitors[0],"/debug/pprof/profile?seconds=5")
                    metrics,ok=load(300 if full else 10,users)
                    Path(f"bin/{mode}-{instances}-{users}-{trial}.prof").write_bytes(profile.result())
                after=snapshot()
                changes={k:round(v-before.get(k,0),4) for k,v in after.items()}
                changes["rss_end_bytes"]=after.get("process_resident_memory_bytes")
                pending=sql("SELECT COUNT(*) FROM knowflow_test.outbox")
                report.append(dict(cache=mode,instances=instances,vus=users,trial=trial+1,
                    seconds=300 if full else 10,metrics=metrics,deltas=changes,unprojected_views=int(pending),passed=ok))
                Path("bin/load.json").write_text(json.dumps(report,ensure_ascii=False,indent=2)+"\n")
                gate=gate and ok
        for p in procs:
            stop(p)
    assert gate,"threshold miss, inspect bin/load.json"
    print("PASS: k6 latency and error checks",len(report))
