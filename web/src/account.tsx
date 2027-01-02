import { useEffect, useRef, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import {
  api,
  date,
  Failure,
  forget,
  message,
  op,
  react,
  signin,
  useData,
  useSession,
  type User,
  type Post,
} from "./api";
import { Avatar, Follow, List, Status } from "./shared";
import { X } from "lucide-react";

export function Auth({ close }: { close: (success?: boolean) => void }) {
  const dlg = useRef<HTMLDialogElement>(null);
  const { update } = useSession();
  const [register, mode] = useState(false),
    [name, set] = useState(""),
    [available, check] = useState("");
  const [err, fail] = useState(""),
    [busy, wait] = useState(false);
  const [pass, password] = useState(""),
    [confirm, confirming] = useState("");
  useEffect(() => {
    dlg.current?.showModal();
  }, []);
  const length = Array.from(name.trim()).length,
    valid = length > 0 && length <= 64;
  useEffect(() => {
    check("");
    if (!register || !valid) return;
    const ctl = new AbortController();
    const timer = setTimeout(
      () =>
        api<{ available: boolean }>(
          "usernames/availability?username=" + encodeURIComponent(name.trim()),
          "GET",
          undefined,
          {},
          ctl.signal,
        )
          .then((v) => check(v.available ? "用户名可用" : "该用户名已注册"))
          .catch((e) => {
            if (!ctl.signal.aborted) check(message(e));
          }),
      350,
    );
    return () => {
      clearTimeout(timer);
      ctl.abort();
    };
  }, [name, register, valid]);
  const bad =
    register && (Array.from(pass).length < 10 || Array.from(pass).length > 128);
  return (
    <dialog ref={dlg} onCancel={() => close()}>
      <button className="right" aria-label="关闭" onClick={() => close()}>
        <X />
      </button>
      <h2>{register ? "加入 KnowFlow" : "欢迎回来"}</h2>
      <form
        onSubmit={async (e) => {
          e.preventDefault();
          if (busy) return;
          wait(true);
          fail("");
          try {
            if (register) {
              await api("users", "POST", {
                username: name,
                password: pass,
                confirm_password: confirm,
              });
              mode(false);
            }
            update(await signin(name, pass));
            close(true);
          } catch (e) {
            fail(
              e instanceof Failure && e.status === 401
                ? "用户名或密码错误，请重试"
                : message(e),
            );
          } finally {
            wait(false);
          }
        }}
      >
        <label>
          用户名
          <input
            required
            autoComplete="username"
            value={name}
            onChange={(e) => set(e.target.value)}
          />
        </label>
        <small role="status">{!valid ? "请输入 1–64 个字符" : available}</small>
        <label>
          密码
          <input
            type="password"
            autoComplete={register ? "new-password" : "current-password"}
            required
            value={pass}
            onChange={(e) => password(e.target.value)}
          />
        </label>
        {bad && <small>密码需为 10–128 个字符</small>}
        {register && (
          <>
            <label>
              确认密码
              <input
                type="password"
                required
                autoComplete="new-password"
                value={confirm}
                onChange={(e) => confirming(e.target.value)}
              />
            </label>
            {confirm && confirm !== pass && <small>两次密码不一致</small>}
          </>
        )}
        <p role="alert">{err}</p>
        <button
          className="primary full"
          disabled={
            busy ||
            !valid ||
            bad ||
            (register && (pass !== confirm || available === "该用户名已注册"))
          }
        >
          {busy ? "提交中…" : register ? "注册并登录" : "登录"}
        </button>
      </form>
      <button
        className="plain full"
        onClick={() => {
          mode(!register);
          fail("");
        }}
      >
        {register ? "已有账号，去登录" : "创建新账号"}
      </button>
    </dialog>
  );
}

interface Device {
  id: string;
  agent: string;
  last_active: string;
  current: boolean;
}
export function Settings({ user }: { user: User }) {
  const { update } = useSession(),
    nav = useNavigate();
  const devices = useData<{ devices: Device[] }>("me/sessions");
  const [msg, set] = useState("");
  async function logout(id = "", current = true) {
    try {
      await api("me/sessions" + (id ? "/" + id : ""), "DELETE");
      if (current) {
        forget();
        update();
        nav("/");
      } else devices.reload();
    } catch (e) {
      set(message(e));
    }
  }
  return (
    <section className="panel">
      <h1>个人资料</h1>
      <form
        onSubmit={async (e) => {
          e.preventDefault();
          try {
            update(
              await api<User>(
                "me",
                "PATCH",
                Object.fromEntries(new FormData(e.currentTarget)),
              ),
            );
            set("已保存资料");
          } catch (e) {
            set(message(e));
          }
        }}
      >
        <label>
          昵称
          <input
            name="nickname"
            required
            defaultValue={user.nickname}
            maxLength={64}
          />
        </label>
        <label>
          头像链接
          <input
            name="avatar"
            type="url"
            pattern="https://.+"
            placeholder="https://"
            defaultValue={user.avatar}
          />
        </label>
        <label>
          个人简介
          <textarea name="bio" defaultValue={user.bio} maxLength={500} />
        </label>
        <button className="primary">保存资料</button>
      </form>
      <p role="status">{msg}</p>
      <h2>登录设备</h2>
      {devices.value ? (
        devices.value.devices.map((d) => (
          <div key={d.id} className="row">
            <div className="grow">
              <strong>
                {d.current ? "当前设备" : "其他设备"} · {date(d.last_active)}
              </strong>
              <p className="muted">{d.agent}</p>
            </div>
            <button onClick={() => logout(d.id, d.current)}>退出</button>
          </div>
        ))
      ) : (
        <Status {...devices} />
      )}
      <button onClick={() => logout()}>退出全部设备</button>
    </section>
  );
}
export function Profile({ id }: { id: string }) {
  const { user } = useSession(),
    profile = useData<User>("users/" + id),
    network = useData<{ followers: number; following: number }>(
      "users/" + id + "/followers",
    );
  const [tab, choose] = useState("articles");
  const u = profile.value;
  return !u ? (
    <Status {...profile} />
  ) : (
    <section className="panel">
      <div className="line">
        <Avatar name={u.nickname} src={u.avatar} />
        <h1 className="grow">{u.nickname}</h1>
        {user?.id === id ? (
          <Link to="/settings">编辑资料</Link>
        ) : (
          <Follow id={id} change={network.reload} />
        )}
      </div>
      <p>{u.bio}</p>
      <nav>
        {Object.entries({
          articles: "文章",
          following: "关注 " + (network.value?.following ?? ""),
          followers: "粉丝 " + (network.value?.followers ?? ""),
        }).map(([key, title]) => (
          <button
            className={tab === key ? "selected" : ""}
            key={key}
            onClick={() => choose(key)}
          >
            {title}
          </button>
        ))}
      </nav>
      <List<User & Post> path={"users/" + id + "/" + tab}>
        {(x) => (
          <Link
            className="row"
            to={tab === "articles" ? "/a/" + x.id : "/u/" + x.id}
          >
            {tab === "articles" ? (
              x.title
            ) : (
              <>
                <Avatar name={x.nickname} src={x.avatar} />
                {x.nickname}
              </>
            )}
          </Link>
        )}
      </List>
    </section>
  );
}
interface Notice {
  id: string;
  actor_id: string;
  nickname: string;
  kind: string;
  read: boolean;
  created_at: string;
  article_id?: string;
  comment_id?: string;
  title: string;
  available: boolean;
}
const kinds: Record<string, string> = {
  like: "赞了你的文章",
  follow: "关注了你",
  comment: "评论了",
  reply: "回复了你",
  published: "发布了",
};
export function Notifications() {
  const { sync } = useSession(),
    nav = useNavigate();
  const [err, set] = useState("");
  async function mark(
    id: string,
    reload: () => void,
    through?: string,
    to?: string,
  ) {
    try {
      await api(
        "me/notifications/" + id + "/read",
        "PUT",
        through ? { through } : undefined,
      );
      sync();
      reload();
      if (to) nav(to);
    } catch (e) {
      set(message(e));
    }
  }
  return (
    <section className="panel">
      <h1>消息中心</h1>
      <div role="alert">{err}</div>
      <List<Notice>
        path="me/notifications"
        empty="还没有消息"
        head={(p, r) => (
          <div className="line">
            <span className="grow">{p.unread} 条未读</span>
            <button onClick={() => mark("all", r, p.through)}>
              全部标为已读
            </button>
          </div>
        )}
      >
        {(n, r) => (
          <button
            className={"row notice " + (n.read ? "" : "unread")}
            onClick={() =>
              mark(
                n.id,
                r,
                undefined,
                n.available
                  ? n.article_id
                    ? "/a/" +
                      n.article_id +
                      (n.comment_id ? "#c" + n.comment_id : "")
                    : "/u/" + n.actor_id
                  : undefined,
              )
            }
          >
            <Avatar name={n.nickname} />
            <span className="grow">
              {n.nickname} {kinds[n.kind]}{" "}
              {n.available ? n.title : "内容不可用"}
            </span>
            <time>{date(n.created_at)}</time>
          </button>
        )}
      </List>
    </section>
  );
}
export function Favorites() {
  const [doing, busy] = useState(""),
    [error, set] = useState("");
  return (
    <section className="panel">
      <h1>我的收藏</h1>
      <p className="muted">仅自己可见</p>
      <div role="alert">{error}</div>
      <List<{ article_id: string; available: boolean; title: string }>
        path="me/favorites"
        empty="还没有收藏文章"
      >
        {(x, r) => (
          <div className="row">
            {x.available ? (
              <Link className="grow" to={"/a/" + x.article_id}>
                {x.title}
              </Link>
            ) : (
              <span className="grow">内容不可用</span>
            )}
            <button
              disabled={!!doing}
              onClick={async () => {
                busy(x.article_id);
                set("");
                try {
                  await react(x.article_id, "favorite", false, op());
                  r();
                } catch (e) {
                  set(message(e));
                } finally {
                  busy("");
                }
              }}
            >
              {doing === x.article_id ? "同步中" : "移除"}
            </button>
          </div>
        )}
      </List>
    </section>
  );
}
