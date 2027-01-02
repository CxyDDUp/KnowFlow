"""End-to-end tests against a private, disposable MySQL 8.4 data directory.

Run from the repository root after building bin/{migrate,api}.
MYSQL_BIN may name the bin directory of a non-default MySQL installation.
"""
from faults import record, recover_search, recover_kafka
from counters_test import check_counters
from search_test import start_search, check_search
from feed_test import check_feed, check_hot
from limits_test import check_limits
from social_test import check_social
from reactions_test import kafka, check_reactions
from comments_test import check_comments
from media_test import start_minio, check_media
from articles_test import check_articles
from accounts_test import call, check_accounts, login, password
import concurrent.futures
import json
import os
from pathlib import Path
import datetime
import shutil
import socket
import subprocess as sp
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request

tools = Path(os.getenv("MYSQL_BIN", str(Path(shutil.which("mysqld") or
                    "/opt/homebrew/opt/mysql@8.4/bin/mysqld").parent)))


def until(fn, timeout=20):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        try:
            if fn():
                return
        except (OSError, sp.CalledProcessError):
            pass
        time.sleep(.1)
    raise AssertionError("timeout waiting for " + str(fn))


def address():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return "127.0.0.1:%d" % s.getsockname()[1]


def request(addr, path, body=None):
    data = None if body is None else json.dumps(body, ensure_ascii=False).encode()
    req = urllib.request.Request("http://" + addr + path, data=data,
                                 headers={"Content-Type": "application/json"})
    try:
        response = urllib.request.urlopen(req, timeout=4)
    except urllib.error.HTTPError as exc:
        response = exc
    with response:
        assert response.headers["X-Request-ID"]
        return response.status, json.load(response)


def register(addr, name):
    return request(addr, "/api/v1/users", {"username": name, "password": password, "confirm_password": password})


def lookup(addr, name):
    return request(addr, "/api/v1/usernames/availability?username=" + urllib.parse.quote(name))


def scenario(root):
    sock = str(root / "db.sock")
    args = [tools / "mysqld", "--no-defaults", "--datadir=" + str(root / "data"),
            "--mysqlx=OFF", "--skip-networking", "--socket=" + sock,
            "--pid-file=" + str(root / "db.pid"), "--log-error=" + str(root / "db.log")]
    sqlargs = [tools / "mysql", "--no-defaults", "--socket=" + sock, "-uroot", "-NBe"]
    sp.run(args + ["--initialize-insecure"], check=True, timeout=90)
    processes = []

    def sql(q):
        return sp.check_output(sqlargs + [q], stderr=sp.PIPE, text=True, timeout=5).strip()

    def start(cmd, env=None, output=sp.DEVNULL):
        proc = sp.Popen(cmd, env=env, stdout=output)
        processes.append(proc)
        return proc

    def start_db():
        db = start(args)
        until(lambda: sql("SELECT 1") == "1")
        return db

    a, b = address(), address()
    env = {**os.environ, "KNOWFLOW_HTTP_ADDR": a, "GIN_MODE": "release",
           "KNOWFLOW_DRAIN_DELAY": "0s", "KNOWFLOW_STORE": "mysql",
           "KNOWFLOW_MYSQL_DSN": "root@unix(" + sock + ")/knowflow_test"}

    for k in list(env):
        if k.startswith(("KNOWFLOW_ADMIN_", "OTEL_")):
            del env[k]
    env.pop("DEEPSEEK_API_KEY",None)
    env.pop("KNOWFLOW_ES_API_KEY",None)
    key = root / "jwt.pem"
    sp.run(["openssl", "genrsa", "-out", key, "2048"], check=True, stderr=sp.PIPE)
    cache_socket = str(root / "redis.sock")
    env.update(KNOWFLOW_LOGIN_PER_MINUTE="100", KNOWFLOW_EVENT_MODE="inline", KNOWFLOW_JWT_KEY=str(key), KNOWFLOW_REDIS_URL="unix://" + cache_socket,
               KNOWFLOW_LOCAL_HTTP="1")

    def start_cache():
        cache = start(["redis-server", "--port", "0", "--unixsocket", cache_socket,
                       "--save", "", "--appendonly", "no", "--dir", str(root)])
        until(lambda: Path(cache_socket).exists() and cache.poll() is None)
        return cache

    def migrate():
        sp.run(["bin/migrate"], env=env, check=True, timeout=30)

    def ready(addr):
        until(lambda: request(addr, "/readyz")[0] == 200)

    def stop(proc):
        proc.terminate()
        assert proc.wait(timeout=25) == 0

    try:
        if os.getenv("KF_TEST_SEARCH")=="1":
            es=start_search(root,env,start,address,until)
        else:
            env.pop("KNOWFLOW_ES_URL",None)
        broker = kafka(root, env, start, address, until)
        start_minio(root, env, start, address, until)
        cache = start_cache()
        sp.run(["go","test","-count=1","-v","./internal/counter"],env={**env,"KF_TEST_REDIS":env["KNOWFLOW_REDIS_URL"]},check=True)
        db = start_db()
        sql("CREATE DATABASE knowflow_test")
        assert sp.run(["bin/api"], env=env, timeout=15).returncode == 1
        migrate()
        migrate()
        assert sql("SELECT count(*) FROM knowflow_test.schema_migrations WHERE dirty=1") == "0"
        if os.getenv("KF_LOAD"):
            from load_test import run_load
            assert os.getenv("KF_TEST_SEARCH")=="1"
            run_load(root,env,sql,start,stop,ready,address)
            return
        api = start(["bin/api"], env)
        ready(a)
        status, user = register(a, " alice ")
        assert status == 201 and user["username"] == "alice"
        assert isinstance(user["id"], str) and user["created_at"].endswith("Z")
        assert register(a, "Alice")[0] == 201
        for name in ["文", "文"*64, "é", "e\u0301", "🦊"*64]:
            assert register(a, name)[0] == 201
            assert lookup(a, name) == (200, {"available": False})
        for name in ["文"*65, "  "]:
            assert register(a, name)[0] == lookup(a, name)[0] == 400
        stop(api)
        migrate()
        api = start(["bin/api"], env)
        api2 = start(["bin/api"], {**env, "KNOWFLOW_HTTP_ADDR": b, "KNOWFLOW_REACTION_MODE":"sync"})
        ready(a)
        ready(b)
        assert lookup(a, "alice") == (200, {"available": False})
        assert register(b, " alice ")[0] == 409
        assert sql("SELECT id FROM knowflow_test.users WHERE username='alice'") == user["id"]
        with concurrent.futures.ThreadPoolExecutor(100) as executor:
            results = list(executor.map(lambda i: register([a,b][i%2], "race")[0], range(100)))
        assert results.count(201) == 1 and results.count(409) == 99, results
        assert sql("SELECT COUNT(*) FROM knowflow_test.users WHERE username='race'") == "1"
        created = sql("SELECT created_at FROM knowflow_test.users WHERE username='alice'")
        fmt = "%Y-%m-%dT%H:%M:%S" + (".%f" if "." in user["created_at"] else "") + "Z"
        assert datetime.datetime.fromisoformat(created) == datetime.datetime.strptime(user["created_at"], fmt)
        check_accounts(a, b, sql, register)
        check_articles(a, b, sql)
        check_media(a, b, sql, env)
        check_comments(a,b,sql)
        check_social(a,b,sql)
        check_feed(env,sql,start,ready,stop,address)
        check_hot(env,root,start,ready,stop,address)
        check_limits(env,start,ready,stop,address)
        if os.getenv("KF_OBSERVE")=="1":
            from observe_test import check_observe
            check_observe(env,sql,start,ready,stop,address,until)
        if os.getenv("KF_TEST_SEARCH")=="1":
            check_search(a,env,sql)
            if os.getenv("KF_EVAL"):
                from evaluate import evaluate
                evaluate(root,a,env,sql)
            if os.getenv("KF_BROWSER")=="1":
                from browser_test import check_browser
                check_browser(root,env,sql,start,address,ready,until)
            if os.getenv("KF_COMPARE")=="1":
                from compare import compare
                compare(a,b,env,start,stop,sql,until)
            es.terminate()
            es.wait(timeout=40)
        assert call(a,"search?q=missing")[0]==503
        if os.getenv("KF_FAULTS")=="1" and os.getenv("KF_TEST_SEARCH")=="1":
            recover_search(root,env,a,sql,start,until)
        check_reactions(a,b,env,sql,start,until,stop,broker)
        if os.getenv("KF_FAULTS")=="1":
            recover_kafka(root,env,a,start,until,stop,sql)
        check_counters(env,sql,b)
        token, _ = login(a)
        stop(cache)
        assert call(b, "me", token=token)[0] == 503
        assert call(a, "auth/login", "POST", {"username": "alice", "password": password})[0] == 503
        assert call(b, "users/" + user["id"])[0] == 200
        assert call(b,"feed/latest")[0]==200
        begin=time.monotonic()
        cache = start_cache()
        until(lambda: call(a, "me", token=token)[0] == 401)
        assert call(a, "me", token=login(b)[0])[0] == 200
        sp.run(["bin/reconcile","-operator","redis-recovery","-repair"],env=env,check=True,timeout=35)
        assert "differences=0" in sp.check_output(["bin/reconcile","-operator","verify"],env=env,text=True)
        assert call(a, "me", token=token)[0]==401
        record("redis_restart_login_rebuild_s",begin)
        print("PASS: Redis outage, public reads, lost sessions and re-login")
        dump = sp.check_output([tools / "mysqldump", "--no-defaults", "--socket=" + sock,
                                "-uroot", "--single-transaction", "--set-gtid-purged=OFF", "knowflow_test"])
        sql("CREATE DATABASE restored")
        sp.run([tools / "mysql", "--no-defaults", "--socket=" + sock, "-uroot", "restored"],
               input=dump, check=True)
        assert sql("SELECT COUNT(*) FROM restored.users") == sql("SELECT COUNT(*) FROM knowflow_test.users")
        sql("UPDATE restored.schema_migrations SET dirty=1")
        invalid = {**env, "KNOWFLOW_MYSQL_DSN": env["KNOWFLOW_MYSQL_DSN"].replace("/knowflow_test", "/restored"), "KNOWFLOW_HTTP_ADDR": address()}
        assert sp.run(["bin/api"], env=invalid, timeout=10).returncode == 1
        print("PASS: UTC precision, backup/restore, dirty schema rejected")
        print("PASS: migrations, restart, Unicode, 2 instances, 100 writes, 1 created")
        stop(api2)
        stop(db)
        assert request(a, "/livez")[0] == 200 and request(a, "/readyz")[0] == 503
        assert lookup(a, "alice")[0] == register(a, "offline")[0] == 503
        assert sp.run(["bin/api"], env={**env, "KNOWFLOW_HTTP_ADDR": b},
                      timeout=14).returncode == 1
        api2 = start(["bin/api"], {**env, "KNOWFLOW_HTTP_ADDR": b, "KNOWFLOW_REACTION_MODE":"sync"})
        time.sleep(.3)
        begin=time.monotonic()
        db = start_db()
        ready(a)
        ready(b)
        assert api.poll() is None and lookup(a, "alice") == (200, {"available": False})
        assert register(a, "offline")[0] == 201
        record("mysql_restart_read_write_s",begin)
        print("PASS: bounded startup, outage, same-process recovery, read and write")
        stop(api)
        stop(api2)
    finally:
        for proc in reversed(processes):
            if proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(timeout=20)
                except sp.TimeoutExpired:
                    proc.kill()
                    proc.wait()


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="kf-", dir="/tmp") as folder:
        try:
            scenario(Path(folder))
        except Exception:
            log = Path(folder) / "db.log"
            if log.exists():
                print(log.read_text()[-1400:])
            raise
