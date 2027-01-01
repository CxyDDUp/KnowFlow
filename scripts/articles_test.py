from accounts_test import call, login
from concurrent.futures import ThreadPoolExecutor


def check_articles(a, b, sql):
    author, _ = login(a)
    reader, _ = login(b, "Alice")

    def create(addr):
        return call(addr, "me/articles", "POST", {"operation_id": "new", "content": {}}, author)[:2]

    with ThreadPoolExecutor(2) as executor:
        first, second = executor.map(create, [a, b])
    assert first == second and first[0] == 201, (first, second)
    aid = first[1]["id"]
    public = "articles/" + aid
    mine = "me/" + public

    def action(path, rev, key, token=author, addr=a, **extra):
        return call(addr, mine + path, "POST" if path else "PUT",
                    {"revision": rev, "operation_id": key, **extra}, token)[:2]

    assert call(a, mine)[0] == 401
    assert call(b, public)[0] == call(b, mine, token=reader)[0] == 404
    assert action("/publish", 1, "blank")[0] == 400
    body = {"title": "  知识库  ", "markdown": "# 初版\n<script>bad()</script>\n\n[x](javascript:alert(1))",
            "tags": ["知识", "Go"], "cover": "https://example.org/c.jpg"}
    assert action("", 1, "bad", reader, content=body)[0] == 404
    for change in ({"title":"文"*121}, {"tags":["a"]*6}, {"markdown":"a"*(1024*1024+1)}):
        assert action("", 1, "invalid", content={**body, **change})[0] == 400
    assert action("", 1, "edit", content=body)[0] == 200
    assert action("", 1, "stale", addr=b, content=body)[0] == 409
    assert call(b, mine, token=author)[1]["revision"] == 2
    assert call(a, public)[0] == 404
    sql("CREATE TRIGGER knowflow_test.fail_event BEFORE INSERT ON knowflow_test.outbox FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='test rollback'")
    assert action("/publish", 2, "p1")[0] == 500
    sql("DROP TRIGGER knowflow_test.fail_event")
    assert sql("SELECT COUNT(*) FROM knowflow_test.article_versions") == "0"
    assert sql("SELECT COUNT(*) FROM knowflow_test.outbox") == "0"
    assert call(a, public)[0] == 404
    with ThreadPoolExecutor(2) as executor:
        one, two = executor.map(lambda addr: action("/publish", 2, "p1", addr=addr), [a,b])
    assert one == two and one[0] == 200, (one,two)
    assert sql("SELECT COUNT(*) FROM knowflow_test.outbox WHERE trace_id!=''") == "1"
    assert action("/publish", 3, "p1")[0] == 409
    assert action("/publish", 3, "p1-again")[0] == 409
    published = call(b, public)[1]
    assert published["content"]["title"] == "知识库"
    assert "<script" not in published["html"] and "javascript:" not in published["html"]
    assert call(a, "articles/"+str(int(aid)+1))[0] == 404
    assert action("", 3, "edit2", content={**body, "title": "新版"})[0] == 200
    again=call(b, public)[1]
    assert again["content"] == published["content"] and again["version"] == published["version"]
    assert again["counts"]["views"] == 2
    for _ in range(2):
        again=call(b, public, headers={"X-Visit-ID":"same-visit"})[1]
    assert again["counts"]["views"] == 3
    assert action("/publish", 4, "p2")[0] == 200
    assert call(b, public)[1]["content"]["title"] == "新版"
    assert action("/delete", 5, "too-early", confirm=True)[0] == 409
    assert action("/withdraw", 5, "withdraw")[0] == 200
    assert call(b, public)[0] == 404
    assert call(b, mine + "/versions/1", token=reader)[0] == 404
    assert call(b, mine + "/versions/1", token=author)[1]["content"] == published["content"]
    assert action("/restore", 6, "restore", source_version=1)[0] == 200
    restored = call(b, public)[1]
    assert restored["version"] == 4 and restored["content"] == published["content"]
    assert len(call(a, mine+"/versions", token=author)[1]["items"]) == 3
    assert call(a, "me/articles", token=author)[1]["items"][0]["id"] == aid
    assert action("/withdraw", 7, "withdraw-again")[0] == 200
    assert action("/delete", 8, "delete")[0] == 400
    assert action("/delete", 8, "delete", confirm=True)[0] == 200
    assert action("/restore", 9, "undo", source_version=1)[0] == 404
    assert action("/publish", 2, "p1") == one
    assert call(b, public)[0] == call(a, mine, token=author)[0] == 404
    assert sql("SELECT COUNT(*) FROM knowflow_test.outbox WHERE aggregatetype='article'") == "6"
    print("PASS: draft privacy, optimistic saves, safe Markdown, rollback, concurrent publish, restore and deletion")
