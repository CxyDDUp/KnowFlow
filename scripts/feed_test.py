from accounts_test import call,login
from comments_test import publish
import time
import statistics


def check_feed(env,sql,start,ready,stop,address):
    expected = []
    for mode in ["pull","push","hybrid"]:
        addr = address()
        proc = start(["bin/api"],{**env,"KNOWFLOW_HTTP_ADDR":addr,
                     "KNOWFLOW_FEED_MODE":mode,"KNOWFLOW_FEED_THRESHOLD":"2"})
        ready(addr)
        author,second,reader,extra = [login(addr,name)[0] for name in ["alice","Alice","é","文"]]
        uid,sid,rid,xid = [call(addr,"me",token=t)[1]["id"] for t in [author,second,reader,extra]]
        def follow(token,user,active):
            result=call(addr,"me/following/"+user,"PUT",{"active":active},token)
            assert result[0]==200,result[:2]
        def page(cursor=""):
            status,body,_=call(addr,"me/feed?cursor="+cursor,token=reader)
            assert status==200,(status,body)
            return body

        if not expected:
            expected=[publish(addr,author if i%2 else second,"feed-%d"%i) for i in range(22)]
        follow(extra,uid,True)
        follow(reader,uid,True)
        follow(reader,sid,True)
        samples=[]
        for _ in range(12):
            then=time.monotonic()
            first=page()
            samples.append(1000*(time.monotonic()-then))
        assert len(first["items"])==20,first
        assert call(addr,"me/feed?cursor="+first["next"],token=extra)[0]==400
        t=time.monotonic()
        new=publish(addr,author,"feed-new-"+mode)
        assert page()["items"][0]["id"]==new
        visible_ms=(time.monotonic()-t)*1000
        prior=first["items"]+page(first["next"])["items"]
        ids=[x["id"] for x in prior if x["id"] in expected]
        assert ids==expected[::-1],(mode,ids)
        writes=sql("SELECT COUNT(*) FROM knowflow_test.feed_entries WHERE recipient IN ("+rid+","+xid+") AND article_id IN ("+",".join(expected)+")")
        assert int(writes)=={"pull":0,"push":33,"hybrid":11}[mode],(mode,writes)
        assert call(addr,"feed/latest")[1]["items"][0]["id"]==new
        hot=call(addr,"feed/hot")
        assert hot[0]==200,hot[:2]
        assert call(addr,"feed/latest?cursor=invalid")[0]==400
        assert call(addr,"me/articles/"+new+"/withdraw","POST",{"operation_id":"withdraw","revision":2},author)[0]==200
        assert new not in [x["id"] for x in page()["items"]]
        follow(reader,uid,False)
        assert all(x["author_id"]==sid for x in page()["items"])
        assert call(addr,"me/feed",token=extra)[1]["items"]
        follow(reader,sid,False)
        follow(extra,uid,False)
        assert not page()["items"]
        print("PASS: feed",mode,"writes",writes,"p50_ms",round(statistics.median(samples),3),
              "create_to_read_ms",round(visible_ms,3))
        stop(proc)
