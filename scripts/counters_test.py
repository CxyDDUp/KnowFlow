from accounts_test import call,login
from concurrent.futures import ThreadPoolExecutor
import struct
import subprocess


def check_counters(env,sql,addr):
    from comments_test import publish
    unread = publish(addr, login(addr, "Alice")[0], "unread-counter")
    last = sql("SELECT MAX(id) FROM knowflow_test.outbox")
    for _ in range(2):
        subprocess.run(["bin/worker","-role","replay","-consumer","counts","-from","1",
                        "-to",last,"-operator","integration"],env=env,check=True,timeout=15)
    sock = env["KNOWFLOW_REDIS_URL"].split("unix://")[1]
    def redis(*args):
        return subprocess.check_output(["redis-cli","-s",sock,"--raw",*args])[:-1]

    assert redis("GET", f"kf:{{{unread}}}:counts:compact") == bytes(20)
    rows = sql("""SELECT r.article_id,r.kind,r.active,o.ordinal FROM knowflow_test.reactions r
        JOIN knowflow_test.user_ordinals o ON r.user_id=o.user_id WHERE r.version>0""")
    assert rows
    for row in rows.splitlines():
        aid,kind,active,ordinal=row.split()
        shard,bit=divmod(int(ordinal),8192)
        assert redis("GETBIT",f"kf:{{{aid}}}:bits:{kind}:{shard}",str(bit)) == active.encode()
        counters=struct.unpack(">IIIQ",redis("GET","kf:{"+aid+"}:counts:compact"))
        expected=sql(f"""SELECT
            (SELECT COUNT(*) FROM knowflow_test.reactions WHERE article_id={aid} AND kind='like' AND active),
            (SELECT COUNT(*) FROM knowflow_test.reactions WHERE article_id={aid} AND kind='favorite' AND active),
            (SELECT COUNT(*) FROM knowflow_test.comments WHERE article_id={aid} AND deleted_at IS NULL),
            (SELECT COUNT(*) FROM knowflow_test.article_views WHERE article_id={aid})""")
        assert counters==tuple(map(int,expected.split()))
    print("PASS: repeated count projection, dense bitmaps and exact MySQL comparison")

    def reconcile(*args):
        return subprocess.check_output(["bin/reconcile","-operator","integration",*args],
                                       text=True,env=env,timeout=20)

    owner = login(addr, "Alice")[0]
    status, draft, _ = call(addr, "me/articles", "POST", {
        "operation_id":"counter-check-draft", "content":{}}, owner)
    assert status == 201
    draft_id = draft["id"]
    draft_key = f"kf:{{{draft_id}}}:counts:compact"
    assert redis("EXISTS",draft_key) == b"0"
    assert "differences=0" in reconcile("-article",draft_id)
    redis("SET",draft_key,"x"*20)
    assert "differences=1" in reconcile("-article",draft_id)
    assert "differences=1" in reconcile("-article",draft_id,"-repair")
    assert "differences=0" in reconcile("-article",draft_id)
    print("PASS: unprojected empty draft accepted, corrupt draft counter detected and repaired")

    aid=sql("SELECT id FROM knowflow_test.articles WHERE state='published' AND draft->>'$.title'='reactions'")
    assert aid
    key=f"kf:{{{aid}}}:counts:compact"
    bit=f"kf:{{{aid}}}:bits:like:0"
    redis("SET",key,"x"*20)
    redis("DEL",bit)
    assert "differences=1" in reconcile("-article",aid)
    assert redis("GET",key)==b"x"*20
    assert "differences=1" in reconcile("-article",aid,"-shard","0","-repair")
    assert "differences=0" in reconcile("-article",aid)
    assert redis("BITCOUNT",bit)==b"1"
    before=sql("SELECT COUNT(*) FROM knowflow_test.notifications")
    token=login(addr,"Alice")[0]
    def write():
        for i in range(10):
            result=call(addr,"me/articles/"+aid+"/reactions/favorite","PUT",
                        {"operation_id":"live%d"%i,"active":i%2==0},token)
            assert result[0]==202, result[:2]
    redis("DEL",key)
    assert "differences=1" in reconcile("-article",aid)
    with ThreadPoolExecutor(2) as executor:
        writes=executor.submit(write)
        reconcile("-repair")
        writes.result()
    reconcile("-repair")
    assert "differences=0" in reconcile()
    assert sql("SELECT COUNT(*) FROM knowflow_test.notifications")==before
    assert sql("SELECT COUNT(*) FROM knowflow_test.rebuild_runs WHERE status!='complete'")=="0"
    print("PASS: drift detection, shard fix, missing counters, live writes, full rebuild and no notification replay")
