from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import secrets
import subprocess
import time
import urllib.request
import urllib.error
from http.server import BaseHTTPRequestHandler,ThreadingHTTPServer
from threading import Thread


def check_observe(env,sql,start,ready,stop,address,until):
    spans=[]
    class Sink(BaseHTTPRequestHandler):
        def do_POST(self):
            spans.append(self.rfile.read(int(self.headers["Content-Length"])))
            self.send_response(200)
            self.send_header("Content-Type","application/x-protobuf")
            self.end_headers()
        def log_message(self,*args):
            pass
    sink=ThreadingHTTPServer(("127.0.0.1",0),Sink)
    Thread(target=sink.serve_forever,daemon=True).start()
    token=secrets.token_hex(24)
    addr,admin=address(),address()
    endpoint="http://127.0.0.1:%d"%sink.server_port
    monitored={**env,"KNOWFLOW_HTTP_ADDR":addr,"KNOWFLOW_ADMIN_ADDR":admin,
               "KNOWFLOW_ADMIN_TOKEN":token,"OTEL_EXPORTER_OTLP_ENDPOINT":endpoint,
               "OTEL_BSP_SCHEDULE_DELAY":"250"}
    proc=start(["bin/api"],monitored)
    ready(addr)
    aid=sql("SELECT MAX(id) FROM knowflow_test.articles WHERE state='published'")
    def get(path):
        req=urllib.request.Request("http://"+admin+path,headers={"Authorization":"Bearer "+token})
        with urllib.request.urlopen(req,timeout=5) as res:
            return res.read().decode()
    def read():
        start=time.perf_counter()
        with urllib.request.urlopen(f"http://{addr}/api/v1/articles/{aid}",timeout=5) as r:
            assert json.load(r)["id"]==aid
            return round(1000*(time.perf_counter()-start),2),r.headers["X-Request-ID"]
    try:
        for url,expected in [("http://"+admin+"/metrics",401),("http://"+addr+"/metrics",404)]:
            try:
                urllib.request.urlopen(url)
                raise AssertionError("unauthorized access")
            except urllib.error.HTTPError as e:
                assert e.code==expected
        baseline=read()[0]
        with ThreadPoolExecutor(2) as pool:
            lock=pool.submit(sql,"LOCK TABLES knowflow_test.articles WRITE; SELECT SLEEP(1.5); UNLOCK TABLES")
            until(lambda:sql("SELECT COUNT(*) FROM information_schema.processlist WHERE STATE='User sleep'")!="0",2)
            pending=pool.submit(read)
            time.sleep(.15)
            sample=get("/debug/pprof/goroutine?debug=2")
            assert "article.Store.Read" in sample and "database/sql" in sample
            lock.result()
            slow,request_id=pending.result()
        after=read()[0]
        assert slow>500 and after<500
        metrics=get("/metrics")
        for keyword in ["knowflow_http_seconds_bucket","knowflow_dead_letters","knowflow_ai_input_today","go_sql_open_connections"]:
            assert keyword in metrics,keyword
        assert token not in metrics and request_id not in metrics
        until(lambda:any(bytes.fromhex(request_id[:32]) in raw and b"mysql.article.read" in raw for raw in spans),10)
        assert len(request_id)==48 and request_id.isalnum()
        last=sql(f"SELECT MAX(id) FROM knowflow_test.outbox WHERE trace_id='{request_id}'")
        subprocess.run(["bin/worker","-role","replay","-consumer","notifications","-from",last,
                      "-to",last,"-operator","monitoring"],env={**monitored,"KNOWFLOW_ADMIN_ADDR":address()},check=True)
        until(lambda:any(bytes.fromhex(request_id[:32]) in raw and b"worker.notifications" in raw for raw in spans),6)
        result=dict(baseline_ms=baseline,blocked_ms=slow,recovered_ms=after,
          route="GET /api/v1/articles/:id",span="mysql.article.read",profile="article.Store.Read → database/sql",
          trace_to_worker=True)
        Path("bin/observe.json").write_text(json.dumps(result,ensure_ascii=False,indent=2)+"\n")
        print("PASS: trace, protected metrics, goroutine and lock recovery",result)
    finally:
        stop(proc)
        sink.shutdown()
        sink.server_close()
