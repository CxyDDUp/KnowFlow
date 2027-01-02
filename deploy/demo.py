"""Load reproducible, original posts over the local HTTPS API."""
import json
import secrets
import ssl
import urllib.request
import urllib.error
from pathlib import Path
import os

base="https://127.0.0.1:8443/api/v1/"
context=ssl.create_default_context(cafile=".local/localhost.crt")
def call(path,body=None,token=None):
    headers={"Content-Type":"application/json"}
    if token:
        headers["Authorization"]="Bearer "+token
    req=urllib.request.Request(base+path,headers=headers,data=None if body is None else json.dumps(body).encode())
    try:
        with urllib.request.urlopen(req,context=context,timeout=8) as r:
            return json.load(r)
    except urllib.error.HTTPError as exc:
        if exc.code==409 and path=="users":
            return None
        raise

posts=[
 ("林舟","Go 服务如何平滑停机",["Go","后端"],"## 先停止接收新请求\n收到退出信号时，先让就绪探针返回不可用。给负载均衡器留出摘除实例的时间，再关闭监听端口。\n\n## 等待在途请求\n给在途操作设置明确的时间预算，超时后记录未完成的请求。"),
 ("小雨","写给读者的检索笔记",["搜索","实践"],"## 从一个问题开始\n先用两个明确的关键词查找文章，再用标签筛选。观察标题和正文里的高亮词，最后打开原文核对上下文。"),
 ("言之","缓存更新时，为什么还要检查版本？",["Redis","架构"],"## 快照和权限\n缓存可以保留一份不变的文章快照。读取前仍要检查当前版本和发布状态，才能在撤回后及时停止展示。"),
 ("林舟","游标分页的边界与实践",["Go","MySQL"],"## 分页大小\n列表默认每页 20 条。第一个请求固定查询时刻，然后用发布时间和文章编号标记最后一条。\n\n## 版本校验\n第二次请求继续使用同一组条件。筛选条件变化后，回到第一页重新查询。")
]
if __name__=="__main__":
    key=Path(".local/demo-password")
    if not key.exists():
        with os.fdopen(os.open(key,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600),"w") as f:
            f.write(secrets.token_urlsafe(24))
    password=key.read_text()
    sessions={}
    for i,(user,title,tags,body) in enumerate(posts):
        if user not in sessions:
            credentials=dict(username=user,password=password)
            call("users",dict(**credentials,confirm_password=password))
            sessions[user]=call("auth/login",credentials)["access_token"]
        token=sessions[user]
        post=call("me/articles",dict(operation_id="demo-v1-"+str(i),content=dict(
            title=title,markdown=body,tags=tags)),token)
        result=call("me/articles/"+post["id"]+"/publish",dict(operation_id="demo-publish",revision=1),token)
        assert call("articles/"+result["id"])["content"]["title"]==title
    print("PASS: HTTPS, demo accounts, four versioned posts and public reads")
