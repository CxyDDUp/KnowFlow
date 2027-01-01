"""Cross-instance account scenarios for mysql_test.py's isolated environment."""
from concurrent.futures import ThreadPoolExecutor
import json
import urllib.error
import urllib.request


def call(addr, path, method="GET", data=None, token=None, cookie=None, headers=None):
    h = {"Content-Type": "application/json", **(headers or {})}
    if token:
        h["Authorization"] = "Bearer " + token
    if cookie:
        h["Cookie"] = cookie
    req = urllib.request.Request("http://" + addr + "/api/v1/" + path,
                                 data=None if data is None else json.dumps(data).encode(),
                                 method=method, headers=h)
    try:
        response = urllib.request.urlopen(req, timeout=6)
    except urllib.error.HTTPError as exc:
        response = exc
    with response:
        assert response.headers["X-Request-ID"]
        return (response.status, json.loads(response.read() or b"null"),
                response.headers.get("Set-Cookie", ""))


password = "kn0wflow-test-密碼"


def login(addr, user="alice"):
    status, body, cookie = call(addr, "auth/login", "POST", {"username": user, "password": password})
    assert status == 200, (status, body)
    assert "HttpOnly" in cookie and "SameSite=Strict" in cookie
    assert set(body) == {"access_token", "expires_in"} and body["expires_in"] == 900
    return body["access_token"], cookie.split(";")[0]


def check_accounts(a, b, sql, register):
    sql("INSERT INTO knowflow_test.users(username,created_at,updated_at) VALUES('legacy',NOW(),NOW())")
    assert register(a, "legacy")[0] == 409
    for name in ("legacy", "unknown", "alice"):
        assert call(a, "auth/login", "POST", {"username": name, "password": "wrong-password"})[:2] == (401, {"error": "unauthorized"})
    assert call(a, "users", "POST", {"username": "nouser"})[0] == 400
    for i, expected in ((9, 400), (10, 201), (128, 201), (129, 400)):
        value = "🍀"*i
        assert call(a, "users", "POST", {"username": "length%d"%i, "password": value,
                                         "confirm_password": value})[0] == expected
    assert call(b, "users", "POST", {"username": "nouser", "password": password,
                                     "confirm_password": password+" "})[0] == 400
    assert sql("SELECT COUNT(DISTINCT password_hash) FROM knowflow_test.users WHERE username IN ('alice','Alice')") == "2"
    t1, c1 = login(a)
    t2, c2 = login(b)
    assert call(b, "me", token=c1.split("=")[1])[0] == 401
    assert call(b, "me", "PATCH", {"username": "changed"}, t1)[0] == 400
    assert call(a, "me", "PATCH", {"avatar": "javascript:alert(1)"}, t2)[0] == 400
    profile = call(b, "me", "PATCH", {"nickname": "林舟", "bio": "作者",
                                     "avatar": "https://example.org/icon.jpg"}, t1)[1]
    assert profile["nickname"] == "林舟" and "password_hash" not in profile
    assert call(a, "users/" + profile["id"])[1] == profile
    devices = call(a, "me/sessions", token=t1)[1]["devices"]
    assert len(devices) == 2 and sum(d["current"] for d in devices) == 1
    assert call(b, "auth/refresh", "POST", cookie=c1)[0] == 403

    def refresh(item):
        return call(item[0], "auth/refresh", "POST", cookie=item[1],
                    headers={"X-KnowFlow-Refresh": "1"})

    with ThreadPoolExecutor(2) as executor:
        result = list(executor.map(refresh, [(a,c1),(b,c1)]))
    assert sorted(r[0] for r in result) == [200,401]
    winner = next(r for r in result if r[0] == 200)
    assert call(a, "me", token=winner[1]["access_token"])[0] == 401
    assert call(a, "me", token=t1)[0] == 401
    assert refresh((b, c2))[0] == 200
    assert call(a, "me", token=t2)[0] == 200
    t3, _ = login(a)
    others = [d for d in call(b, "me/sessions", token=t2)[1]["devices"] if not d["current"]]
    assert call(a, "me/sessions/"+others[0]["id"], "DELETE", token=t2)[0] == 204
    assert call(b, "me", token=t3)[0] == 401
    assert call(b, "me/sessions/current", "DELETE", token=t2)[0] == 204
    assert call(a, "me", token=t2)[0] == 401
    t1, c1 = login(a)
    t2, _ = login(b)
    assert call(b, "me/sessions", "DELETE", token=t2)[0] == 204
    assert refresh((a,c1))[0] == 401
    assert all(call(a, "me", token=t)[0] == 401 for t in (t1,t2))
    print("PASS: reserved accounts, profiles, password bounds, two-device rotation race and revocation")
