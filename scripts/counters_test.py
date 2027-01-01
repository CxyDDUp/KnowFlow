import struct
import subprocess


def check_counters(env,sql):
    last = sql("SELECT MAX(id) FROM knowflow_test.outbox")
    for _ in range(2):
        subprocess.run(["bin/worker","-role","replay","-consumer","counts","-from","1",
                        "-to",last,"-operator","integration"],env=env,check=True,timeout=15)
    sock = env["KNOWFLOW_REDIS_URL"].split("unix://")[1]
    def redis(*args):
        return subprocess.check_output(["redis-cli","-s",sock,"--raw",*args])[:-1]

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
