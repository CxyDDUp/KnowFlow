import hashlib
import os
import secrets
import struct
import subprocess
import urllib.request
import zlib

from accounts_test import call, login


def start_minio(root, env, start, address, until):
    addr = address()
    endpoint = "http://" + addr
    key, secret = secrets.token_hex(10), secrets.token_hex(20)
    proc = start(["minio", "server", "--address", addr, str(root / "bucket")],
                 {**os.environ, "MINIO_ROOT_USER": key, "MINIO_ROOT_PASSWORD": secret,
                  "MINIO_BROWSER": "off", "MINIO_UPDATE": "off", "HOME": str(root)})
    until(lambda: proc.poll() is None and urllib.request.urlopen(
        endpoint + "/minio/health/ready", timeout=1).status == 200)
    env.update(KNOWFLOW_OBJECT_STORE="minio", KNOWFLOW_OBJECT_ENDPOINT=endpoint,
               KNOWFLOW_OBJECT_ACCESS=key, KNOWFLOW_OBJECT_SECRET=secret,
               KNOWFLOW_OBJECT_BUCKET="knowflow-test")
    subprocess.run(["bin/media", "init"], env=env, check=True, timeout=15)


def png():
    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind+data))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR",struct.pack(">IIBBBBB",1,1,8,2,0,0,0))
            + chunk(b"IDAT",zlib.compress(b"\0\0\0\0")) + chunk(b"IEND",b""))


def check_media(a, b, sql, env):
    token, _ = login(a)
    reader, _ = login(b, "Alice")
    def new(owner, key):
        result = call(a, "me/articles", "POST", {"content": {}, "operation_id": key}, owner)
        assert result[0] == 201, result[:2]
        return "me/articles/" + result[1]["id"]

    path = new(token, "media")
    def upload(data, owner=token, target=path, mime="image/png", expected=200):
        status, ticket, _ = call(a, target+"/uploads", "POST", {"mime": mime, "size": len(data),
                                      "sha256": hashlib.sha256(data).hexdigest()}, owner)
        assert status == 201, (status, ticket)
        put(ticket, data, mime)
        complete = "me/media/"+ticket["id"]+"/complete"
        assert call(a, complete, "POST", token=reader if owner == token else token)[0] == 404
        result = call(b, complete, "POST", token=owner)
        assert result[0] == expected, result[:2]
        return ticket

    def put(ticket, data, mime):
        req = urllib.request.Request(ticket["upload_url"], method="PUT", data=data,
                                     headers={"Content-Type": mime})
        with urllib.request.urlopen(req) as r:
            assert r.status == 200

    def read(ticket, owner=None):
        route = ("me/" if owner else "") + "media/"+ticket["id"]
        req = urllib.request.Request("http://"+b+"/api/v1/"+route,
                     headers={"Authorization": "Bearer "+owner} if owner else {})
        with urllib.request.urlopen(req) as r:
            assert r.headers["Content-Type"] == "image/png"
            return r.read()

    def save(rev, ticket):
        body = {"title":"媒体", "markdown":"![图]("+ticket["path"]+")","cover":ticket["path"]}
        result = call(a, path, "PUT", {"revision":rev,"operation_id":str(rev),"content":body}, token)
        assert result[0] == 200, result[:2]

    def apply(rev, cmd="publish", **more):
        return call(b, path+"/"+cmd, "POST", {"operation_id":cmd+str(rev),"revision":rev,**more}, token)[0]

    invalid = upload(png(), mime="video/mp4", expected=400)
    save(1,invalid)
    assert apply(2) == 400
    foreign = upload(png(), reader, new(reader, "foreign"))
    save(2,foreign)
    assert apply(3) == 400
    assert call(b, path, token=token)[1]["revision"] == 3
    image = upload(png())
    assert read(image, token) == png()
    assert call(b, "media/"+image["id"])[0] == 404
    save(3,image)
    assert apply(4) == 200
    put(image, b"replacement", "image/png")
    assert read(image) == png()
    draft = upload(png())
    save(5,draft)
    assert call(b,"media/"+draft["id"])[0] == 404
    assert apply(6,"withdraw") == 200
    assert call(b,"media/"+image["id"])[0] == 404
    unused = [upload(png())["id"] for _ in range(5)]
    sql("UPDATE knowflow_test.media SET created_at=UTC_TIMESTAMP()-INTERVAL 25 HOUR")
    subprocess.run(["bin/media","cleanup"],env=env,check=True,timeout=30)
    assert sql("SELECT COUNT(*) FROM knowflow_test.media WHERE state='deleted' AND id IN ("+",".join(unused)+")") == "5"
    assert read(draft,token) == read(image,token) == png()
    assert apply(7,"restore",source_version=1) == 200
    assert read(image) == png()
    print("PASS: MinIO direct uploads, validation, ownership, immutable bytes, withdrawal, draft/history retention and 5 orphans")
