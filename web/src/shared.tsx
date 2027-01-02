import { useState, useEffect, type ReactNode } from "react";
import { Link, useLocation } from "react-router-dom";
import {
  api,
  type Page,
  message,
  useSession,
  useData,
  type Post,
  date,
} from "./api";
import { Eye, Heart, MessageCircle, RefreshCw } from "lucide-react";
import DOMPurify from "dompurify";

export function Status({
  error,
  reload,
}: {
  error?: string;
  reload?: () => void;
}) {
  return (
    <p role="status" className={error ? "error" : "muted"}>
      {error || "正在加载…"}{" "}
      {error && reload && (
        <button onClick={reload}>
          <RefreshCw />
          重试
        </button>
      )}
    </p>
  );
}
export function Avatar({ name, src }: { name: string; src?: string }) {
  return src ? (
    <img className="avatar" src={src} alt="" />
  ) : (
    <span className={"avatar tone" + ((name?.codePointAt(0) || 0) % 4)}>
      {Array.from(name || "知")[0]}
    </span>
  );
}
export function Follow({ id, change }: { id: string; change?: () => void }) {
  const { user, login } = useSession();
  const status = useData<{ active: boolean }>(
    user && user.id !== id ? "me/following/" + id : "",
  );
  const [error, set] = useState("");
  if (user?.id === id) return null;
  const active = status.value?.active;
  return (
    <>
      <button
        className={active ? "" : "tint"}
        disabled={!!user && !status.value && !status.error}
        onClick={async () => {
          if (!user) return login();
          if (status.error) return status.reload();
          try {
            await api("me/following/" + id, "PUT", { active: !active });
            set("");
            status.reload();
            change?.();
          } catch (e) {
            set(message(e));
          }
        }}
      >
        {status.error ? "重试" : active ? "已关注" : "关注"}
      </button>
      {error && <small role="alert">{error}</small>}
    </>
  );
}
export function Cards({ post: p }: { post: Post }) {
  const render = (s: string) => (
    <span
      dangerouslySetInnerHTML={{
        __html: DOMPurify.sanitize(s, {
          ALLOWED_TAGS: ["mark"],
          ALLOWED_ATTR: [],
        }),
      }}
    />
  );
  const preview = p.highlight?.markdown?.[0];
  return (
    <article className="card">
      <div className="line">
        <Link className="line author" to={"/u/" + p.author_id}>
          <Avatar name={p.nickname} />
          {p.nickname || "作者"}
        </Link>
        <time>{date(p.published_at)}</time>
      </div>
      <Link to={"/a/" + p.id} className="story">
        {p.cover && (
          <img
            className="cover"
            alt=""
            src={p.cover}
            onError={(e) => (e.currentTarget.hidden = true)}
          />
        )}
        <h2>{p.highlight?.title ? render(p.highlight.title[0]) : p.title}</h2>
        {(preview || p.excerpt) && (
          <p>
            {preview
              ? render(preview)
              : p.excerpt
                  ?.replace(/<script[\s\S]*?<\/script>/gi, "")
                  .replace(/!\[[^\]]*\]\([^)]*\)/g, "")
                  .replace(/!?\[([^\]]*)\]\([^)]*\)/g, "$1")
                  .replace(/[#*>`]/g, " ")}
          </p>
        )}
      </Link>
      <div className="line wrap foot">
        {p.counts && (
          <>
            <span>
              <Eye />
              {p.counts.views}
            </span>
            <span>
              <Heart />
              {p.counts.likes}
            </span>
            <span>
              <MessageCircle />
              {p.counts.comments}
            </span>
          </>
        )}
        <span className="grow" />
        {p.tags?.map((t, i) => (
          <Link
            key={i}
            className="tag"
            to={"/search?tag=" + encodeURIComponent(t)}
          >
            {t}
          </Link>
        ))}
      </div>
    </article>
  );
}
type Entry = { id?: string; article_id?: string; version?: number };
type ListProps<T> = {
  path: string;
  param?: "before" | "cursor" | "after";
  empty?: string;
  children: (x: T, reload: () => void) => ReactNode;
  rev?: number;
  head?: (p: Page<T>, reload: () => void) => ReactNode;
};
export function List<T extends Entry>(props: ListProps<T>) {
  const { user } = useSession();
  return <Rows key={props.path + user?.id} {...props} />;
}
function Rows<T extends Entry>({
  path,
  param = "before",
  empty = "暂无内容",
  children,
  rev,
  head,
}: ListProps<T>) {
  const loc = useLocation();
  const historyKey = "kf:" + loc.key + path;
  const [size, more] = useState(
    () => Number(sessionStorage.getItem(historyKey)) || 1,
  );
  const [pages, set] = useState<Page<T>[]>([]);
  const [error, fail] = useState("");
  const [nonce, update] = useState(0);
  const [busy, wait] = useState(true);
  const reload = () => update((n) => n + 1);
  const next = (p: Page<T>) => {
    const row = p.items.at(-1);
    return param === "before"
      ? p.items.length === 20
        ? path.endsWith("/versions")
          ? row?.version
          : row?.id || row?.article_id
        : undefined
      : p.next;
  };
  useEffect(() => {
    const ctl = new AbortController();
    async function run() {
      wait(true);
      fail("");
      let dest = path;
      const all: Page<T>[] = [];
      for (let i = 0; i < size; i++) {
        const page = await api<Page<T>>(dest, "GET", undefined, {}, ctl.signal);
        if (ctl.signal.aborted) return;
        all.push(page);
        const cursor = next(page);
        if (!cursor) break;
        dest =
          path +
          (path.includes("?") ? "&" : "?") +
          param +
          "=" +
          encodeURIComponent(cursor);
      }
      set(all);
      wait(false);
    }
    run().catch((e) => {
      if (!ctl.signal.aborted) {
        fail(message(e));
        set([]);
        wait(false);
      }
    });
    return () => ctl.abort();
  }, [path, size, rev, nonce]);
  const last = pages.at(-1);
  const rows = pages.flatMap((p) => p.items);
  return (
    <>
      {pages[0] && head?.(pages[0], reload)}
      {rows.map((x, i) => (
        <div key={i + "-" + (x.id || x.article_id)}>{children(x, reload)}</div>
      ))}
      <div className="end">
        {busy || error ? (
          <Status
            error={error}
            reload={() => {
              more(1);
              sessionStorage.removeItem(historyKey);
              reload();
            }}
          />
        ) : !rows.length ? (
          empty
        ) : last && next(last) ? (
          <button
            onClick={() => {
              sessionStorage.setItem(historyKey, String(size + 1));
              more(size + 1);
            }}
          >
            加载更多
          </button>
        ) : (
          "已到末尾"
        )}
      </div>
    </>
  );
}
