import json
import time
import urllib.request
import urllib.error
from accounts_test import call, password


def check_limits(env,start,ready,stop,address):
    addrs = [address(), address()]
    config = env.copy()
    config.pop("KNOWFLOW_LOGIN_PER_MINUTE")
    servers = [start(["bin/api"],{**config,"KNOWFLOW_HTTP_ADDR":a}) for a in addrs]
    for addr in addrs:
        ready(addr)
    def attempt(addr,user):
        return call(addr,"auth/login","POST",{"username":user,"password":password})[0]

    for i in range(10):
        assert attempt(addrs[i%2],"length10")==401
    req=urllib.request.Request("http://"+addrs[1]+"/api/v1/auth/login",
            data=json.dumps({"username":" length10 ","password":password}).encode(),
            headers={"Content-Type":"application/json"})
    try:
        urllib.request.urlopen(req,timeout=5)
        raise AssertionError("missing throttling")
    except urllib.error.HTTPError as exc:
        assert exc.code==429 and 1<=int(exc.headers["Retry-After"])<=6
        wait=int(exc.headers["Retry-After"])
        assert json.load(exc)["retry_after"]==wait
    assert attempt(addrs[0],"length128")==401
    time.sleep(wait+.1)
    assert attempt(addrs[0],"length10")==401
    for server in servers:
        stop(server)
    print("PASS: shared two-instance token bucket, normalized identity, fairness, Retry-After and refill")
