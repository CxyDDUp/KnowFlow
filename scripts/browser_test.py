"""Two isolated browser contexts. Only the model endpoint is replaced at build time."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import subprocess as sp
from threading import Thread
import urllib.request


class Model(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        data=json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        prompt=data["messages"][1]["content"]
        answer="本文介绍分页。"
        if prompt.startswith("{"):
            evidence=json.loads(prompt)["evidence"]
            source=next((c for c in evidence if "每页 20 条" in c["text"]),None)
            answer=json.dumps(dict(answer="默认每页 20 条。",sources=[source["number"]]) if source
                              else dict(answer="本文没有提供这一信息。",sources=[]))
        body=json.dumps(dict(choices=[dict(message=dict(content=answer),finish_reason="stop")],
                          usage=dict(prompt_tokens=42,completion_tokens=12))).encode()
        self.send_response(200)
        self.send_header("Content-Type","application/json")
        self.end_headers()
        self.wfile.write(body)


def check_browser(root, env, sql, start, address, ready, until):
    model=ThreadingHTTPServer(("127.0.0.1",0),Model)
    Thread(target=model.serve_forever,daemon=True).start()
    src=Path("internal/knowledge/model.go").resolve()
    fixture=root/"fixture.go"
    original="https://api.deepseek.com/chat/completions"
    assert original in src.read_text()
    fixture.write_text(src.read_text().replace(original,"http://127.0.0.1:%d"%model.server_port))
    overlay=root/"overlay.json"
    overlay.write_text(json.dumps({"Replace":{str(src):str(fixture)}}))
    sp.run(["go","build","-overlay",str(overlay),"-o",str(root/"browser-api"),"./cmd/api"],check=True)
    addr,site=address(),address()
    api=start([root/"browser-api"],{**env,"KNOWFLOW_HTTP_ADDR":addr,"KNOWFLOW_REACTION_MODE":"sync",
        "DEEPSEEK_API_KEY":"offline-fixture","KNOWFLOW_AI_DAILY_TOKENS":"100000"})
    ready(addr)
    client={k:os.environ[k] for k in ("PATH","HOME","TMPDIR","LANG","PLAYWRIGHT_BROWSERS_PATH") if k in os.environ}
    web=start(["node","web/node_modules/vite/bin/vite.js","web","--strictPort","--port",site.split(":")[1]],
              {**client,"KF_API":"http://"+addr})
    base="http://"+site
    until(lambda: urllib.request.urlopen(base,timeout=1).status==200)
    try:
        for width in (1440,390):
            args=["node","web/tests/journeys.mjs",base,str(width)]
            sp.run(args+["publish"],env=client,check=True,timeout=100)
            aid=Path(f"bin/article-{width}").read_text().strip()
            assert aid.isdigit()
            assert sql(f"SELECT COUNT(*) FROM knowflow_test.article_versions WHERE article_id={aid}")=="1"
            events=sql(f"SELECT id FROM knowflow_test.outbox WHERE aggregateid='{aid}' AND aggregatetype='article'").split()
            assert len(events)==1
            for consumer in ("knowledge","search"):
                sp.run(["bin/worker","-role","replay","-consumer",consumer,"-from",events[0],"-to",events[0],
                        "-operator","browser"],env=env,check=True,timeout=25)
            with urllib.request.urlopen(urllib.request.Request(env["KNOWFLOW_ES_URL"]+"/knowflow-articles/_refresh",method="POST")):
                pass
            sp.run(args+["read",aid],env=client,check=True,timeout=150)
            print("PASS: author and reader journeys",width,"local model fixture")
    finally:
        model.shutdown()
        model.server_close()
        for p in (web,api):
            p.terminate()
            p.wait(timeout=20)
