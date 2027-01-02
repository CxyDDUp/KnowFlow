"""Exercise real Debezium capture in a private disposable KRaft/MySQL environment."""
import json
import os
from pathlib import Path
import secrets
import shutil
import subprocess as sp
import tempfile
import time
from mysql_test import address, tools, until
from reactions_test import kafka


def scenario(root):
    processes = []
    env = {k:v for k,v in os.environ.items() if not k.startswith(("KNOWFLOW_", "OTEL_", "DEEPSEEK_"))}
    evidence={}
    def timing(key,started):
        evidence[key]=round(time.monotonic()-started,3)
    logfile = (root/"connect.log").open("w")

    def start(args, env):
        p = sp.Popen(args, env=env, stdout=logfile, stderr=sp.STDOUT)
        processes.append(p)
        return p

    try:
        broker = kafka(root,env,start,address,until)
        tcp, sock = address(),str(root/"mysql.sock")
        port = tcp.split(":")[1]
        args = [tools/"mysqld","--no-defaults","--datadir="+str(root/"db"),"--mysqlx=OFF",
                "--bind-address=127.0.0.1","--port="+port,"--socket="+sock,
                "--server-id=710","--log-bin="+str(root/"binlog"),"--binlog-format=ROW",
                "--pid-file="+str(root/"db.pid"),"--log-error="+str(root/"db.log")]
        sp.run(args+["--initialize-insecure"],check=True,timeout=90)
        password=secrets.token_hex(20)
        init=root/"init.sql"
        init.write_text("ALTER USER 'root'@'localhost' IDENTIFIED BY '"+password+"';\n")
        start(args+["--init-file="+str(init)],env)
        client=root/"mysql.cnf"
        client.write_text("[client]\nuser=root\npassword="+password+"\nsocket="+sock+"\n")
        def sql(q):
            return sp.check_output([tools/"mysql","--defaults-file="+str(client),"-NBe",q],
                                   text=True,stderr=sp.PIPE,timeout=5).strip()
        until(lambda:sql("SELECT 1")=="1")
        sql("CREATE DATABASE knowflow_cdc")
        cdcpass=secrets.token_hex(24)
        sql("CREATE USER 'capture'@'127.0.0.1' IDENTIFIED BY '"+cdcpass+"'")
        sql("GRANT SELECT, RELOAD, SHOW DATABASES, REPLICATION SLAVE, REPLICATION CLIENT, LOCK TABLES ON *.* TO 'capture'@'127.0.0.1'")
        env.update(KNOWFLOW_MYSQL_DSN="root:"+password+"@unix("+sock+")/knowflow_cdc",
                   LOG_DIR=str(root/"logs"), KAFKA_HEAP_OPTS="-Xms128m -Xmx384m")
        sp.run(["bin/migrate"],env=env,check=True)
        plugins=Path("bin/connect38/debezium-connector-mysql").resolve()
        assert plugins.is_dir(),"install Debezium connector first"
        config=root/"connect.properties"
        bootstrap=env["KNOWFLOW_KAFKA_BROKERS"]
        rest=address()
        config.write_text(f"""bootstrap.servers={bootstrap}
listeners=http://{rest}
rest.advertised.host.name=127.0.0.1
plugin.path={plugins.parent}
key.converter=org.apache.kafka.connect.storage.StringConverter
value.converter=org.apache.kafka.connect.storage.StringConverter
offset.storage.file.filename={root}/offsets
offset.flush.interval.ms=1000
""")
        connector=root/"mysql.properties"
        connector.write_text(Path("deploy/connect/outbox.properties").read_text()+f"""
database.hostname=127.0.0.1
database.port={port}
database.user=capture
database.password={cdcpass}
database.allowPublicKeyRetrieval=true
database.ssl.mode=disabled
database.include.list=knowflow_cdc
table.include.list=knowflow_cdc.outbox
schema.history.internal.kafka.bootstrap.servers={bootstrap}
""")
        def event(i):
            data=json.dumps(dict(id=str(i),key="1:2",type="follow.changed",version=i,
                                 created_at="2027-01-01T00:00:00Z",data=dict(user_id="1",author_id="2",active=True)))
            sql(f"""INSERT INTO knowflow_cdc.outbox VALUES({i},'follow','1:2','follow.changed',{i},'{data}','trace',UTC_TIMESTAMP(6))""")
        def count(table):
            return int(sql("SELECT COUNT(*) FROM knowflow_cdc."+table))
        event(1)
        connect_cmd=[shutil.which("connect-standalone") or "connect-standalone.sh",config,connector]
        connect=start(connect_cmd,env)
        worker=start(["bin/worker","-role","notifications"],env)
        until(lambda:count("event_receipts")==1,65)
        assert count("notifications")==1
        event(2)
        until(lambda:count("event_receipts")==2,25)
        worker.kill()
        worker.wait()
        event(3)
        begin=time.monotonic()
        worker=start(["bin/worker","-role","notifications"],env)
        until(lambda:count("event_receipts")==3,65)
        timing("worker_restart_s",begin)
        assert count("notifications")==3
        sp.run(["bin/worker","-role","replay","-from","1","-to","3","-operator","integration"],env=env,check=True)
        assert count("notifications")==3 and count("replay_log")==1
        assert count("dead_letters")==0
        sql("CREATE TRIGGER knowflow_cdc.reject_message BEFORE INSERT ON knowflow_cdc.notifications FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='temporary projector fault'")
        event(4)
        until(lambda:count("dead_letters")==1,25)
        assert count("event_receipts")==3
        sql("DROP TRIGGER knowflow_cdc.reject_message")
        shard,position=sql("SELECT shard,position_id FROM knowflow_cdc.dead_letters").split()
        begin=time.monotonic()
        sp.run(["bin/worker","-role","redrive","-partition",shard,"-offset",position,
                "-operator","integration"],env=env,check=True)
        assert count("event_receipts")==count("notifications")==4
        assert sql("SELECT resolved_by FROM knowflow_cdc.dead_letters")=="integration"
        timing("redrive_s",begin)
        connect.terminate()
        connect.wait(timeout=40)
        event(5)
        assert count("outbox")==5 and count("notifications")==4
        inspect=sp.check_output(["bin/worker","-role","inspect"],env=env,text=True)
        assert "pending 1 dead 0" in inspect
        begin=time.monotonic()
        connect=start(connect_cmd,env)
        until(lambda:count("notifications")==5,70)
        assert count("event_receipts")==5
        timing("cdc_restart_s",begin)
        Path("bin/cdc.json").write_text(json.dumps(evidence,indent=2)+"\n")
        print("PASS: stopped CDC retained pending event then caught up",evidence)
        print("PASS: retry exhaustion, dead-letter isolation, repaired delivery and operator audit")
        print("PASS: Debezium snapshot and binlog, Kafka consumer restart, replay and receipt deduplication")
    except Exception:
        lines=(root/"connect.log").read_text(errors="ignore").splitlines()
        for line in [x for x in lines if any(k in x for k in ("ERROR","Caused by","Exception:","WARN")) and "password" not in x.lower()][-15:]:
            print(line[:400])
        raise
    finally:
        for proc in reversed(processes):
            if proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(timeout=15)
                except sp.TimeoutExpired:
                    proc.kill()
                    proc.wait()
        logfile.close()


if __name__=="__main__":
    with tempfile.TemporaryDirectory(dir="/tmp",prefix="kf-cdc-") as folder:
        scenario(Path(folder))
