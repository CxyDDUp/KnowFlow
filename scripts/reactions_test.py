from accounts_test import call, login
from comments_test import publish
import os
import shutil
import subprocess
import socket


def kafka(root, env, start, address, until):
    broker, controller = address(), address()
    config = root / "broker.properties"
    config.write_text(f"""process.roles=broker,controller
node.id=1
controller.quorum.bootstrap.servers={controller}
listeners=PLAINTEXT://{broker},CONTROLLER://{controller}
advertised.listeners=PLAINTEXT://{broker}
controller.listener.names=CONTROLLER
listener.security.protocol.map=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT
inter.broker.listener.name=PLAINTEXT
log.dirs={root}/kafka
offsets.topic.replication.factor=1
transaction.state.log.replication.factor=1
transaction.state.log.min.isr=1
group.initial.rebalance.delay.ms=0
""")
    def tool(name):
        return shutil.which("kafka-"+name) or "kafka-"+name+".sh"

    opts = {**os.environ, "LOG_DIR":str(root / "logs"), "KAFKA_HEAP_OPTS":"-Xms128m -Xmx384m"}
    storage = tool("storage")
    cluster = subprocess.check_output([storage,"random-uuid"],env=opts,text=True).strip().splitlines()[-1]
    subprocess.run([storage,"format","--standalone","-t",cluster,"-c",config],env=opts,check=True,timeout=30)
    process = start([tool("server-start"),config],opts)
    def ready():
        with socket.create_connection(("127.0.0.1",int(broker.split(":")[1])),timeout=.4):
            return process.poll() is None
    until(ready,40)
    subprocess.run([tool("topics"),"--create","--bootstrap-server",broker,"--topic","knowflow.reactions",
                    "--partitions","3","--replication-factor","1"],env=opts,check=True,timeout=35)
    env.update(KNOWFLOW_KAFKA_BROKERS=broker, KNOWFLOW_REACTION_MODE="kafka")
    return process


def check_reactions(a,b,env,sql,start,until,stop,broker):
    author, reader = login(a)[0], login(b,"Alice")[0]
    aid = publish(a,author,"reactions")
    path = "me/articles/"+aid+"/reactions"
    def submit(addr, op, active, kind="like"):
        return call(addr,path+"/"+kind,"PUT",{"operation_id":op,"active":active},reader)[:2]

    def status(op):
        return call(a,"me/operations/"+op,token=reader)[1]["status"]

    def summary():
        return call(b,path,token=reader)[1]

    assert submit(b,"sync",True)[1]["status"] == "applied"
    assert summary()["likes"] == 1 and summary()["liked"]
    assert submit(b,"sync-off",False)[1]["status"] == "applied"
    assert summary()["likes"] == 0
    for op,active in [("one",True),("two",False),("three",True),("three",True)]:
        result = submit(a,op,active)
        assert result[0] == 202 and result[1]["status"] == "queued", result
    assert submit(a,"one",False)[0] == 409
    assert call(b,"me/operations/one",token=author)[0] == 404
    assert summary()["likes"] == 0
    worker = start(["bin/worker"],env)
    until(lambda: status("three") == "applied",30)
    assert status("one") in ("applied","superseded") and status("two") in ("applied","superseded")
    assert summary()["likes"] == 1
    assert submit(a,"save",True,"favorite")[0] == 202
    until(lambda: status("save") == "applied")
    assert call(a,"me/favorites",token=author)[1]["items"] == []
    assert call(b,"me/favorites",token=reader)[1]["items"][0]["title"] == "reactions"
    assert call(a,"me/articles/"+aid+"/withdraw","POST",{"operation_id":"hide","revision":2},author)[0] == 200
    assert call(a,"me/favorites",token=reader)[1]["items"] == [{"article_id":aid,"available":False}]
    assert submit(a,"remove",False,"favorite")[0] == 202
    until(lambda: status("remove") == "applied")
    assert call(a,"me/favorites",token=reader)[1]["items"] == []
    assert call(a,"me/articles/"+aid+"/restore","POST",
                {"operation_id":"restore","revision":3,"source_version":1},author)[0] == 200
    assert summary()["likes"] == 1
    stop(worker)
    broker.terminate()
    broker.wait(timeout=30)
    assert submit(a,"offline-like",False)[0] == 503
    assert status("offline-like") == "unconfirmed" and summary()["liked"]
    print("PASS: sync baseline, Kafka accepted vs applied, coalescing, private favorites, hidden targets and broker outage")
