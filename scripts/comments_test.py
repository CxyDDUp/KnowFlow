from accounts_test import call, login
from concurrent.futures import ThreadPoolExecutor


def publish(addr, token, key):
    status, result, _ = call(addr, "me/articles", "POST", {
        "operation_id": key, "content":{"title":key, "markdown":"讨论"}},token)
    assert status == 201, (status,result)
    aid = result["id"]
    assert call(addr, "me/articles/"+aid+"/publish", "POST",
                {"operation_id": "publish", "revision":1}, token)[0] == 200
    return aid


def check_comments(a,b,sql):
    author = login(a)[0]
    reader = login(b,"Alice")[0]
    aid = publish(a,author,"comments")
    other = publish(a,reader,"another")
    path = "articles/"+aid+"/comments"

    def add(key, body="你好", reply="", token=reader, addr=b, article=aid):
        return call(addr,"articles/"+article+"/comments","POST",
                    {"operation_id":key, "body":body, "reply_to":reply},token)[:2]

    assert add("guest",token=None)[0] == 401
    assert add("invalid"," ")[0] == add("long","字"*2001)[0] == 400
    with ThreadPoolExecutor(2) as executor:
        one,two = executor.map(lambda addr:add("main",addr=addr),[a,b])
    assert one == two and one[0] == 201, (one,two)
    root = one[1]["id"]
    assert add("main","other")[0] == 409
    assert add("cross",reply=root,article=other)[0] == 404
    first = add("answer",reply=root,token=author)[1]["id"]
    second = add("again",reply=first)[1]["id"]
    assert call(a,path+"/"+root,"DELETE",token=author)[0] == 403
    with ThreadPoolExecutor(8) as executor:
        assert all(n == 204 for n in executor.map(
            lambda i:call([a,b][i%2],path+"/"+root,"DELETE",token=reader)[0],range(8)))
    assert sql("SELECT COUNT(*) FROM knowflow_test.outbox WHERE aggregatetype='comment' AND aggregateid='"+root+"'") == "2"
    page = call(a,path)[1]
    assert page["count"] == 2 and len(page["items"]) == 3
    assert page["items"][0]["deleted"] and "body" not in page["items"][0]
    assert page["items"][2]["root_id"] == root and page["items"][2]["reply_to"] == first
    assert call(a,"me/articles/"+aid+"/withdraw","POST",{"operation_id":"hide","revision":2},author)[0] == 200
    assert call(b,path)[0] == add("hidden",reply=first)[0] == 404
    assert call(a,"me/articles/"+aid+"/restore","POST",{"operation_id":"show","revision":3,"source_version":1},author)[0] == 200
    assert call(b,path)[1]["count"] == 2
    assert call(a,path+"/"+second,"DELETE",token=reader)[0] == 204
    assert call(a,path+"/"+first,"DELETE",token=author)[0] == 204
    assert call(b,path)[1] == {"items":[], "count":0}
    for i in range(22):
        assert add("page%d"%i, "文"*2000 if i==0 else "ok")[0] == 201
    page = call(a,path)[1]
    more = call(b,path+"?after="+page["next"])[1]
    assert len(page["items"]) == 20 and len(more["items"]) == 2
    assert len({x["id"] for x in page["items"]+more["items"]}) == 22
    print("PASS: comment idempotency, threads, permissions, concurrent deletes, paging and visibility")
