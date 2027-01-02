"""Install only the Outbox connector in the private Compose network."""
from pathlib import Path
import json
import subprocess as sp
import time
import sys
import re

group=sys.argv[1]
assert group in ("events","search","full")
cmd=["./deploy/stack.sh",group,"exec","-T"]
def run(service,args,data=None):
    return sp.run(cmd+[service]+args,input=data,text=True,capture_output=True,timeout=15)
def pairs(file):
    return dict(row.split("=",1) for row in Path(file).read_text().splitlines() if row and not row.startswith("#"))

password=pairs(".local/compose.env")["CDC_PASSWORD"]
if not re.fullmatch("[a-f0-9]{32}",password):
    raise ValueError("expected generated CDC password")
sql=f"""CREATE USER IF NOT EXISTS 'capture'@'%' IDENTIFIED BY '{password}';
GRANT RELOAD,SHOW DATABASES,REPLICATION SLAVE,REPLICATION CLIENT ON *.* TO 'capture'@'%';
GRANT SELECT,LOCK TABLES ON knowflow.* TO 'capture'@'%';"""
r=run("mysql",["sh","-c",'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot'],sql)
if r.returncode:
    raise RuntimeError("CDC grants failed")
config=pairs("deploy/connect/outbox.properties")
name=config.pop("name")
config.update({"database.hostname":"mysql","database.port":"3306","database.user":"capture",
    "database.password":password,"database.allowPublicKeyRetrieval":"true","database.ssl.mode":"disabled",
    "database.include.list":"knowflow","table.include.list":"knowflow.outbox",
    "schema.history.internal.kafka.bootstrap.servers":"kafka:9092"})
url="http://localhost:8083/connectors/"+name
for _ in range(60):
    r=run("connect",["curl","-fsS","--max-time","10","-X","PUT","-H","Content-Type: application/json",
                     "--data-binary","@-",url+"/config"],json.dumps(config))
    if not r.returncode:
        break
    time.sleep(2)
else:
    raise RuntimeError("Kafka Connect configuration failed")
for _ in range(60):
    r=run("connect",["curl","-fsS",url+"/status"])
    if not r.returncode:
        data=json.loads(r.stdout)
        if data["tasks"] and all(t["state"]=="RUNNING" for t in data["tasks"]):
            print("PASS: Outbox connector running")
            break
    time.sleep(2)
else:
    raise RuntimeError("check private Kafka Connect task status")
