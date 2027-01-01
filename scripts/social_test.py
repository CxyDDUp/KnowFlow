from accounts_test import call,login
from comments_test import publish


def check_social(a,b,sql):
    author = login(a,"文")[0]
    reader = login(b,"é")[0]
    uid = call(a,"me",token=author)[1]["id"]
    rid = call(b,"me",token=reader)[1]["id"]
    path = "me/following/"+uid

    def inbox(token=author):
        status,box,_ = call(a,"me/notifications",token=token)
        assert status == 200, box
        return box

    def follow(active):
        assert call(b,path,"PUT",{"active":active},reader)[0] == 200

    assert call(a,path,"PUT",{"active":True},author)[0] == 400
    follow(True)
    follow(True)
    assert call(b,"users/"+uid+"/followers")[1]["followers"] == 1
    assert call(a,"users/"+rid+"/following")[1]["items"][0]["id"] == uid
    first = inbox()
    assert first["unread"] == 1 and first["items"][0]["kind"] == "follow"
    aid = publish(a,author,"private-later")
    assert call(b,"me/following/articles",token=reader)[1]["items"][0]["id"] == aid
    assert call(b,"users/"+uid+"/articles")[1]["items"][0]["id"] == aid
    assert inbox(reader)["items"][0]["kind"] == "published"
    comments = "articles/"+aid+"/comments"
    data = {"operation_id":"greet","body":"好文"}
    for _ in range(2):
        cid = call(a,comments,"POST",data,reader)[1]["id"]
    assert inbox()["unread"] == 2
    for addr in [a,b]:
        assert call(addr,"me/notifications/all/read","PUT",{"through":first["through"]},author)[0] == 204
    current = inbox()
    assert current["unread"] == 1 and current["items"][0]["kind"] == "comment"
    single = "me/notifications/"+current["through"]+"/read"
    for addr in [b,a]:
        assert call(addr,single,"PUT",token=author)[0] == 204
    assert inbox()["unread"] == 0
    assert call(a,comments,"POST",{"operation_id":"reply","body":"谢谢","reply_to":cid},author)[0] == 201
    assert inbox(reader)["items"][0]["kind"] == "reply"
    assert call(a,comments,"POST",{"operation_id":"mine","body":"补充"},author)[0] == 201
    assert inbox()["unread"] == 0
    for kind in ["favorite","like"]:
        assert call(b,"me/articles/"+aid+"/reactions/"+kind,"PUT",
                    {"active":True,"operation_id":"my-"+kind},reader)[0] == 202
    assert inbox()["unread"] == 1 and inbox()["items"][0]["kind"] == "like"
    follow(False)
    assert call(b,"me/following/articles",token=reader)[1]["items"] == []
    assert call(a,"me/articles/"+aid+"/withdraw","POST",{"operation_id":"hide","revision":2},author)[0] == 200
    for user in [author,reader]:
        for item in inbox(user)["items"]:
            if item["kind"]!="follow":
                assert not item["available"] and "title" not in item and "article_id" not in item
    print("PASS: follows, public profiles, current visibility, notification deduplication, read boundaries and no self notifications")
