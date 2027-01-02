"""Check two named pods directly, then roll a distinct image forward and back."""
from contextlib import contextmanager
from concurrent.futures import ThreadPoolExecutor
import json
import os
from pathlib import Path
import secrets
import subprocess as sp
import sys
import time
import urllib.request

sys.path.insert(0,"scripts")
from mysql_test import address,until,register,lookup,request
from accounts_test import call,login,password
from comments_test import publish

os.environ["KUBECONFIG"]=str(Path("bin/kubeconfig").resolve())
k=["kubectl","--context","kind-knowflow","-n","knowflow"]
def run(*args):
    return sp.check_output(k+list(args),text=True,timeout=190).strip()

@contextmanager
def forwards():
    pods=json.loads(run("get","pods","-l","app=api","-o","json"))["items"]
    live=[p["metadata"]["name"] for p in pods if "deletionTimestamp" not in p["metadata"]
          and p["status"].get("containerStatuses")
          and all(c["ready"] for c in p["status"]["containerStatuses"])]
    assert len(live)==2,live
    children=[]
    try:
        addrs=[]
        for pod in live:
            addr=address()
            children.append(sp.Popen(k+["port-forward","--address","127.0.0.1",pod,addr.split(":")[1]+":8080"],
                                     stdout=sp.DEVNULL))
            until(lambda:urllib.request.urlopen("http://"+addr+"/readyz",timeout=1).status==200,20)
            addrs.append(addr)
        yield addrs
    finally:
        for p in children:
            p.terminate()
            p.wait(timeout=10)

def rollout(image,*args):
    with forwards() as old:
        print(run(*args))
        def draining():
            for addr in old:
                if request(addr,"/readyz")[0]==503:
                    assert request(addr,"/livez")[0]==200
                    assert lookup(addr,name)[0]==503
                    return True
            return False
        until(draining,45)
    print(run("rollout","status","deployment/api","--timeout=120s"))
    assert run("get","deployment/api","-o","jsonpath={.spec.template.spec.containers[0].image}")==image
    with forwards() as addrs:
        for addr in addrs:
            assert lookup(addr,name)[1]["available"] is False
            assert call(addr,"articles/"+aid)[1]["content"]["title"]==title

name="kind-"+secrets.token_hex(4)
title="跨实例测试 "+name
with forwards() as addrs:
    a,b=addrs
    with ThreadPoolExecutor(8) as pool:
        statuses=list(pool.map(lambda i:register(addrs[i%2],name)[0],range(10)))
    assert statuses.count(201)==1 and statuses.count(409)==9,statuses
    assert register(b,name+"-reader")[0]==201
    author=login(a,name)[0]
    reader=login(b,name+"-reader")[0]
    for i in range(11):
        attempt=call(addrs[i%2],"auth/login","POST",dict(username=name+"-unused",password=password))
        assert attempt[0]==(429 if i==10 else 401),attempt[0]
    aid=publish(a,author,title)
    for addr in [a,b]*4:
        assert call(addr,"articles/"+aid)[0]==200
        assert any(r["id"]==aid for r in call(addr,"feed/latest")[1]["items"])
    path="me/articles/"+aid
    assert call(b,path+"/reactions/like","PUT",dict(operation_id="one",active=True),reader)[0]==202
    until(lambda:call(a,"me/operations/one",token=reader)[1]["status"]=="applied",40)
    assert call(a,path+"/reactions",token=reader)[1]["liked"]
    assert call(a,path+"/withdraw","POST",dict(operation_id="hide",revision=2),author)[0]==200
    assert call(b,"articles/"+aid)[0]==404
    assert all(r["id"]!=aid for r in call(b,"feed/latest")[1]["items"])
    assert call(a,path+"/restore","POST",dict(operation_id="restore",revision=3,source_version=1),author)[0]==200
    assert call(a,"me/sessions/current","DELETE",token=author)[0]==204
    assert call(b,"me",token=author)[0]==401
    print("PASS: cross-pod uniqueness, shared limits, reactions, withdrawal and session revocation")
rollout("knowflow:m27-candidate","set","image","deployment/api","api=knowflow:m27-candidate")
rollout("knowflow:m27","rollout","undo","deployment/api")
for replicas in (2,1):
    print(run("scale","deployment/reactions","--replicas="+str(replicas)))
    print(run("rollout","status","deployment/reactions","--timeout=60s"))
    assert run("get","deployment/api","-o","jsonpath={.status.readyReplicas}")=="2"
print("PASS: API drain, independent worker scale-out and scale-in")
print(run("rollout","restart","deployment/mysql"))
print(run("rollout","status","deployment/mysql","--timeout=150s"))
print(run("rollout","status","deployment/api","--timeout=120s"))
with forwards() as addrs:
    for addr in addrs:
        assert call(addr,"articles/"+aid)[1]["content"]["title"]==title
print("PASS: upgrade, rollback, PVC restart, original published content preserved")
