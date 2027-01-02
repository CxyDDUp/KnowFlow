import { useEffect, useState, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import {
  BrowserRouter,
  Routes,
  Route,
  Link,
  NavLink,
  useLocation,
  useParams,
  useSearchParams,
  useNavigate,
  useNavigationType,
} from "react-router-dom";
import {
  Bell,
  Bookmark,
  Compass,
  Search,
  Flame,
  Settings2,
  Users,
  Clock3,
  SquarePen,
  ArrowUpRight,
  Hash,
} from "lucide-react";
import {
  api,
  date,
  refresh,
  useSession,
  Session,
  useData,
  type User,
  type Post,
  type Page,
  message,
  Failure,
} from "./api";
import { Auth, Favorites, Notifications, Profile, Settings } from "./account";
import { Avatar, Cards, List, Status } from "./shared";
import { Create, Editor, Studio } from "./editor";
import { Reader } from "./reader";
import "./style.css";

function Find() {
  const [params] = useSearchParams();
  const [input, set] = useState(params.get("q") || ""),
    [search, ask] = useState("");
  const nav = useNavigate();
  useEffect(() => {
    const timer = setTimeout(() => ask(input.trim()), 300);
    return () => clearTimeout(timer);
  }, [input]);
  const suggestions = useData<Page<Post>>(
    search ? "search/suggest?q=" + encodeURIComponent(search) : "",
  );
  return (
    <form
      role="search"
      className="find"
      onSubmit={(e) => {
        e.preventDefault();
        if (input.trim()) nav("/search?q=" + encodeURIComponent(input.trim()));
      }}
    >
      <button aria-label="搜索">
        <Search />
      </button>
      <input
        placeholder="搜索文章、知识点…"
        aria-label="搜索文章"
        value={input}
        onChange={(e) => set(e.target.value)}
      />
      {!!suggestions.value?.items.length && (
        <div className="dropdown">
          {suggestions.value.items.slice(0, 5).map((p) => (
            <Link key={p.id} to={"/a/" + p.id}>
              {p.title}
            </Link>
          ))}
        </div>
      )}
    </form>
  );
}
function Header({ rev }: { rev: number }) {
  const { user, login } = useSession();
  const loc = useLocation();
  const inbox = useData<Page<never>>(user ? "me/notifications" : "", rev);
  const n = inbox.value?.unread;
  return (
    <header>
      <div className="bar">
        <Link to="/" className="logo">
          <svg width="35" height="35" viewBox="0 0 36 36" fill="currentColor">
            <path d="M3 8Q3 4 7 4H13V16L25 4H34L20 19 34 32H22L13 23V32H7Q3 32 3 28Z" />
            <circle cx="28" cy="17" r="3" fill="#ffab5c" />
          </svg>
          KnowFlow
        </Link>
        <NavLink className="navhome" to="/">
          发现
        </NavLink>
        <Find key={loc.key} />
        {user ? (
          <>
            <Create />
            <Link aria-label="消息" className="bell" to="/inbox">
              <Bell />
              {!!n && <b>{n}</b>}
            </Link>
            <Link aria-label="个人主页" to={"/u/" + user.id}>
              <Avatar name={user.nickname} src={user.avatar} />
            </Link>
          </>
        ) : (
          <button className="primary" onClick={login}>
            登录
          </button>
        )}
      </div>
    </header>
  );
}
function Rail() {
  const { user, login } = useSession(),
    hot = useData<Page<Post>>("feed/hot");
  const tags = Array.from(
    new Set(hot.value?.items.flatMap((x) => x.tags || [])),
  ).slice(0, 9);
  return (
    <aside className="rail">
      <section className="box">
        <h3>
          <Flame />
          本周热门
        </h3>
        {hot.value ? (
          hot.value.items.length ? (
            hot.value.items.slice(0, 5).map((p, i) => (
              <Link className="rank" key={p.id} to={"/a/" + p.id}>
                <b>0{i + 1}</b>
                <span>{p.title}</span>
              </Link>
            ))
          ) : (
            <small>暂无热门内容</small>
          )
        ) : (
          <Status {...hot} />
        )}
      </section>
      {!!tags.length && (
        <section className="box">
          <h3>
            <Hash />
            探索话题
          </h3>
          <div className="line wrap">
            {tags.map((t) => (
              <Link
                className="tag"
                key={t}
                to={"/search?tag=" + encodeURIComponent(t)}
              >
                {t}
              </Link>
            ))}
          </div>
        </section>
      )}
      {!user && (
        <button className="tint full" onClick={login}>
          登录后关注作者 <ArrowUpRight />
        </button>
      )}
      <footer>KnowFlow · 中文技术社区</footer>
    </aside>
  );
}
function Home() {
  const { user, login } = useSession(),
    [params] = useSearchParams();
  const channel = params.get("channel") || "latest";
  return (
    <>
      <section className="hero">
        <svg
          viewBox="0 0 420 170"
          preserveAspectRatio="xMaxYMid slice"
          aria-hidden="true"
        >
          <circle cx="312" cy="66" r="40" fill="#ffc376" />
          {Array.from({ length: 28 }, (_, i) => (
            <path
              key={i}
              fill="none"
              stroke={i < 14 ? "#45a694" : "#0e7069"}
              strokeWidth="1.2"
              d={
                "M -10 " +
                (70 + i * 5) +
                " Q 110 " +
                (165 + i * 2) +
                " 210 " +
                (85 + i * 4) +
                " T 470 " +
                (82 + i * 6)
              }
            />
          ))}
          <path d="M218 45L246 34 235 57 230 46Z" fill="#005e58" />
          <path d="M230 46L246 34" stroke="white" />
        </svg>
        <div>KNOWFLOW &nbsp; / &nbsp; 探索</div>
        <h1>发现值得深读的文章</h1>
        <p>从一篇文章出发，循着原文找到答案。</p>
      </section>
      <section className="box stream">
        <nav>
          {[
            ["latest", "最新", Clock3],
            ["hot", "热门", Flame],
            ["following", "关注", Users],
          ].map(([key, title, Icon]) => (
            <Link
              key={String(key)}
              className={channel === key ? "selected" : ""}
              to={"/?channel=" + key}
            >
              <Icon />
              {String(title)}
            </Link>
          ))}
        </nav>
        {channel === "following" && !user ? (
          <div className="end">
            <button onClick={login}>登录后查看关注动态</button>
          </div>
        ) : (
          <List<Post>
            param="cursor"
            path={
              channel === "following"
                ? "me/feed"
                : channel === "hot"
                  ? "feed/hot"
                  : "feed/latest"
            }
            empty={
              channel === "following"
                ? "还没有关注动态，去文章页关注感兴趣的作者吧。"
                : "还没有公开文章。"
            }
          >
            {(p) => <Cards post={p} />}
          </List>
        )}
      </section>
    </>
  );
}
function Results() {
  const [p, set] = useSearchParams();
  const q = p.get("q") || "",
    tag = p.get("tag") || "",
    rank = p.get("rank") || "bm25";
  return (
    <section className="box stream">
      <div className="filters">
        <h1>搜索结果 · {q || "# " + tag}</h1>
        <form
          className="line wrap"
          onSubmit={(e) => {
            e.preventDefault();
            set({
              q,
              tag: String(new FormData(e.currentTarget).get("tag")).trim(),
              rank,
            });
          }}
        >
          <input
            name="tag"
            aria-label="标签过滤"
            placeholder="按标签筛选"
            key={tag}
            defaultValue={tag}
          />
          <button>筛选</button>
          <select
            aria-label="排序"
            value={rank}
            onChange={(e) => set({ q, tag, rank: e.target.value })}
          >
            <option value="bm25">相关度</option>
            <option value="boost">综合排序</option>
            <option value="decay">时效优先</option>
            <option value="hot">热度优先</option>
          </select>
        </form>
      </div>
      {q || tag ? (
        <List<Post>
          path={"search?" + new URLSearchParams({ q, tag, rank })}
          param="cursor"
          empty="没有找到结果，试试其他关键词或清除标签。"
        >
          {(post) => <Cards post={post} />}
        </List>
      ) : (
        <p className="end">请输入关键词或标签</p>
      )}
    </section>
  );
}
function Private({ children }: { children: ReactNode }) {
  const { user, login } = useSession();
  return user ? (
    <div key={user.id}>{children}</div>
  ) : (
    <div className="panel">
      <button onClick={login}>请登录后继续</button>
    </div>
  );
}
function Item({ kind }: { kind: string }) {
  const id = useParams().id || "";
  if (!/^[1-9]\d*$/.test(id)) return <p>链接无效</p>;
  return kind === "u" ? (
    <Profile key={id} id={id} />
  ) : kind === "a" ? (
    <Reader key={id} id={id} />
  ) : (
    <Private>
      <Editor key={id} id={id} />
    </Private>
  );
}
function App() {
  const [user, update] = useState<User>(),
    [open, toggle] = useState(false),
    [loading, wait] = useState(true),
    [error, fail] = useState(""),
    [rev, increment] = useState(0);
  const loc = useLocation(),
    type = useNavigationType();
  const sync = () => increment((n) => n + 1);
  useEffect(() => {
    async function bootstrap() {
      try {
        await refresh();
        update(await api<User>("me"));
      } catch (e) {
        if (!(e instanceof Failure && e.status === 401)) fail(message(e));
      } finally {
        wait(false);
      }
    }
    void bootstrap();
    const expired = () => {
      toggle(true);
      fail("登录已过期，请重新登录");
    };
    window.addEventListener("expired", expired);
    const timer = setInterval(sync, 45000);
    return () => {
      window.removeEventListener("expired", expired);
      clearInterval(timer);
    };
  }, []);
  useEffect(() => {
    if (loading) return;
    sync();
    history.scrollRestoration = "manual";
    const k = "scroll:" + loc.key;
    const y = type === "POP" ? Number(sessionStorage.getItem(k)) : 0;
    const restore = () => window.scrollTo(0, y);
    restore();
    const observer = new ResizeObserver(restore);
    if (y) observer.observe(document.body);
    const stop = () => observer.disconnect();
    const t = setTimeout(stop, 1800);
    window.addEventListener("wheel", stop);
    window.addEventListener("touchstart", stop);
    const save = () => sessionStorage.setItem(k, String(window.scrollY));
    window.addEventListener("scroll", save);
    return () => {
      stop();
      clearTimeout(t);
      window.removeEventListener("scroll", save);
      window.removeEventListener("wheel", stop);
      window.removeEventListener("touchstart", stop);
    };
  }, [loc.key, loading]);
  if (loading) return <div className="end">正在连接 KnowFlow…</div>;
  const wide = loc.pathname.startsWith("/edit/");
  return (
    <Session.Provider
      value={{
        user,
        update: (u) => {
          fail("");
          update(u);
          sync();
        },
        login: () => toggle(true),
        sync,
      }}
    >
      <Header key={user?.id} rev={rev} />
      {error && (
        <div className="end" role="alert">
          {error} <button onClick={() => location.reload()}>重试连接</button>
        </div>
      )}
      <div className={"layout " + (wide ? "wide" : "")}>
        <nav className="side">
          <NavLink to="/">
            <Compass />
            发现
          </NavLink>
          <NavLink to="/studio">
            <SquarePen />
            创作中心
          </NavLink>
          <NavLink to="/favorites">
            <Bookmark />
            收藏
          </NavLink>
          <NavLink to="/inbox">
            <Bell />
            消息
          </NavLink>
          <NavLink to="/settings">
            <Settings2 />
            设置
          </NavLink>
        </nav>
        <main>
          <Routes>
            <Route path="/" element={<Home />} />
            <Route path="/search" element={<Results />} />
            {["u", "a", "edit"].map((k) => (
              <Route
                key={k}
                path={"/" + k + "/:id"}
                element={<Item kind={k} />}
              />
            ))}
            <Route
              path="/studio"
              element={
                <Private>
                  <Studio />
                </Private>
              }
            />
            <Route
              path="/favorites"
              element={
                <Private>
                  <Favorites />
                </Private>
              }
            />
            <Route
              path="/inbox"
              element={
                <Private>
                  <Notifications />
                </Private>
              }
            />
            <Route
              path="/settings"
              element={<Private>{user && <Settings user={user} />}</Private>}
            />
            <Route
              path="*"
              element={<Link to="/">页面不存在，返回首页</Link>}
            />
          </Routes>
        </main>
        {!wide && <Rail key={loc.key} />}
      </div>
      {open && (
        <Auth
          close={(success) => {
            toggle(false);
            if (error && !success) update(undefined);
          }}
        />
      )}
    </Session.Provider>
  );
}
createRoot(document.getElementById("root")!).render(
  <BrowserRouter>
    <App />
  </BrowserRouter>,
);
