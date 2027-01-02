import { useState, useEffect, useRef } from "react";
import { Link, useLocation, useSearchParams } from "react-router-dom";
import { Bookmark, Heart, Sparkles, Copy, Send } from "lucide-react";
import {
  api,
  date,
  Failure,
  message,
  op,
  raw,
  react,
  useData,
  useSession,
  type User,
  type Draft,
} from "./api";
import { Avatar, Follow, List, Status } from "./shared";
import { Body } from "./editor";

interface Comment {
  id: string;
  body: string;
  author_id: string;
  created_at: string;
  reply_user?: string;
  reply_to?: string;
  deleted: boolean;
}
function Name({ id }: { id: string }) {
  const u = useData<User>("users/" + id);
  return <Link to={"/u/" + id}>{u.value?.nickname || "读者 " + id}</Link>;
}
function Comments({ id }: { id: string }) {
  const { user, login } = useSession(),
    path = "articles/" + id + "/comments";
  const [body, write] = useState(""),
    [reply, to] = useState<Comment>(),
    [err, set] = useState(""),
    [busy, wait] = useState(false),
    [rev, update] = useState(0);
  const key = useRef(op());
  const input = useRef<HTMLTextAreaElement>(null);
  const hash = useLocation().hash;
  useEffect(() => {
    if (!hash) return;
    const find = () => {
      const el = document.getElementById(hash.slice(1));
      if (el) {
        el.scrollIntoView({ block: "center" });
        return true;
      }
    };
    if (find()) return;
    const observer = new MutationObserver(() => {
      if (find()) observer.disconnect();
    });
    observer.observe(document.body, { subtree: true, childList: true });
    return () => observer.disconnect();
  }, [hash]);
  return (
    <section className="panel">
      <h2>讨论</h2>
      {reply && (
        <div>
          回复 <Name id={reply.author_id} />{" "}
          <button
            onClick={() => {
              to(undefined);
              key.current = op();
            }}
          >
            取消回复
          </button>
        </div>
      )}
      <textarea
        ref={input}
        value={body}
        aria-label="评论"
        onChange={(e) => {
          key.current = op();
          write(e.target.value);
        }}
        placeholder="分享你的思考…"
      />
      <button
        className="primary"
        disabled={busy || !body.trim()}
        onClick={async () => {
          if (!user) return login();
          wait(true);
          set("");
          try {
            await api(path, "POST", {
              body,
              reply_to: reply?.id,
              operation_id: key.current,
            });
            key.current = op();
            write("");
            to(undefined);
            update((n) => n + 1);
          } catch (e) {
            set(message(e));
          } finally {
            wait(false);
          }
        }}
      >
        发表评论
      </button>
      <span role="alert">{err}</span>
      <List<Comment>
        path={path}
        rev={rev}
        param="after"
        empty="还没有评论，来聊聊这篇文章吧。"
      >
        {(c, r) => (
          <div
            id={"c" + c.id}
            className={"comment " + (c.reply_to ? "indent" : "")}
          >
            <Name id={c.author_id} />{" "}
            {c.reply_user && (
              <>
                回复 <Name id={c.reply_user} />
              </>
            )}{" "}
            <time>{date(c.created_at)}</time>
            <p>{c.deleted ? "评论已删除" : c.body}</p>
            {!c.deleted && (
              <button
                onClick={() => {
                  to(c);
                  key.current = op();
                  input.current?.focus();
                }}
              >
                回复
              </button>
            )}
            {!c.deleted && user?.id === c.author_id && (
              <button
                onClick={async () => {
                  try {
                    await api(path + "/" + c.id, "DELETE");
                    r();
                  } catch (e) {
                    set(message(e));
                  }
                }}
              >
                删除
              </button>
            )}
          </div>
        )}
      </List>
    </section>
  );
}
function Actions({ id }: { id: string }) {
  const { user, login } = useSession();
  const result = useData<{
    liked: boolean;
    saved: boolean;
    likes: number;
    favorites: number;
  }>((user ? "me/" : "") + "articles/" + id + "/reactions");
  const [pending, set] = useState(""),
    [err, fail] = useState("");
  const state = result.value;
  async function change(kind: string, active: boolean) {
    if (!user) return login();
    set(kind);
    fail("");
    try {
      await react(id, kind, active, op());
    } catch (e) {
      fail(message(e));
    } finally {
      set("");
      result.reload();
    }
  }
  return state ? (
    <div className="line wrap actions">
      <button
        aria-pressed={state.liked}
        disabled={!!pending}
        onClick={() => change("like", !state.liked)}
      >
        <Heart />
        {state.liked ? "已赞" : "点赞"} {state.likes}
      </button>
      <button
        aria-pressed={state.saved}
        disabled={!!pending}
        onClick={() => change("favorite", !state.saved)}
      >
        <Bookmark />
        {state.saved ? "已收藏" : "收藏"} {state.favorites}
      </button>
      <small role="status">{pending ? "待同步…" : err}</small>
    </div>
  ) : (
    <Status {...result} />
  );
}
interface Citation {
  number: number;
  heading: string;
  start: number;
  end: number;
  text: string;
}
interface Answer {
  id: string;
  answer: string;
  citations: Citation[];
  version: number;
  article_id: string;
}
function Ask({ doc, onChange }: { doc: Draft; onChange: () => void }) {
  const { user, login } = useSession(),
    [params, setParams] = useSearchParams(),
    history = params.get("answer");
  const [question, type] = useState(""),
    [answer, show] = useState(""),
    [refs, cite] = useState<Citation[]>([]),
    [status, set] = useState(""),
    [working, wait] = useState(false),
    [selected, mark] = useState<Citation>();
  const controller = useRef<AbortController | null>(null),
    key = useRef(op());
  const [answerID, identify] = useState("");
  const clear = () => {
    show("");
    cite([]);
    mark(undefined);
    identify("");
  };
  useEffect(
    () => () => {
      controller.current?.abort();
    },
    [],
  );
  useEffect(() => {
    if (!user) {
      controller.current?.abort();
      clear();
      return;
    }
    if (!history) return;
    const ctl = new AbortController();
    clear();
    api<Answer>("me/answers/" + history, "GET", undefined, {}, ctl.signal)
      .then((v) => {
        if (v.article_id !== doc.id || v.version !== doc.version)
          throw Error("旧版本回答不可用，请重新提问");
        identify(v.id);
        show(v.answer);
        cite(v.citations);
        set("");
      })
      .catch((e) => {
        if (!ctl.signal.aborted) set(message(e));
      });
    return () => ctl.abort();
  }, [history, user?.id, doc.id, doc.version]);
  async function ask() {
    if (!user) return login();
    if (history) setParams({}, { replace: true });
    const ctl = new AbortController();
    controller.current = ctl;
    wait(true);
    clear();
    set("正在查找原文依据…");
    try {
      const res = await raw(
        "me/articles/" + doc.id + "/ask",
        "POST",
        { question, version: doc.version, operation_id: key.current },
        {},
        ctl.signal,
      );
      const stream = res.body!.pipeThrough(new TextDecoderStream()).getReader();
      let buffer = "",
        done = false;
      for (;;) {
        const part = await stream.read();
        if (part.done) break;
        buffer += part.value;
        const frames = buffer.replaceAll("\r\n", "\n").split("\n\n");
        buffer = frames.pop()!;
        for (const frame of frames) {
          const event = frame.match(/event:\s*(\w+)/)?.[1],
            json = frame.match(/data:\s*(.*)/)?.[1];
          if (!json) continue;
          const data = JSON.parse(json);
          if (event === "sources") cite(data.citations);
          if (event === "delta") {
            show((t) => t + data.text);
            set("正在回答…");
          }
          if (event === "interrupted") {
            clear();
            onChange();
            throw Error("原文已变更，回答未完成");
          }
          if (event === "done") {
            identify(data.id);
            done = true;
            key.current = op();
            set("");
          }
        }
      }
      if (!done) throw Error("连接中断，回答未完成");
    } catch (e) {
      if (e instanceof Failure && [404, 409].includes(e.status)) {
        clear();
        onChange();
      }
      set(ctl.signal.aborted ? "已停止，回答未完成" : message(e));
    } finally {
      wait(false);
    }
  }
  async function locate(c: Citation) {
    try {
      const current = await api<Answer>("me/answers/" + answerID);
      const source = current.citations.find((r) => r.number === c.number);
      if (
        !source ||
        current.version !== doc.version ||
        new TextDecoder().decode(
          new TextEncoder().encode(doc.content.markdown).slice(c.start, c.end),
        ) !== source.text
      )
        throw Error("原文已更新");
      mark(c);
    } catch (e) {
      clear();
      onChange();
      set(message(e));
    }
  }
  useEffect(() => {
    if (selected)
      document.getElementById("source")?.scrollIntoView({ block: "center" });
  }, [selected]);
  const bytes = selected && new TextEncoder().encode(doc.content.markdown);
  return (
    <section className="panel ask">
      <h2>
        <Sparkles /> 问这篇文章
      </h2>
      <p className="muted">只依据当前版本回答，回答仅自己可见。</p>
      <form
        className="line"
        onSubmit={(e) => {
          e.preventDefault();
          if (!working) void ask();
        }}
      >
        <input
          aria-label="问题"
          placeholder="输入你想了解的问题"
          value={question}
          disabled={working}
          onChange={(e) => {
            type(e.target.value);
            key.current = op();
          }}
        />
        {working ? (
          <button type="button" onClick={() => controller.current?.abort()}>
            停止
          </button>
        ) : (
          <button className="primary" disabled={!question.trim()}>
            <Send />
            {answer ? "重新提问" : "提问"}
          </button>
        )}
      </form>
      <p role="status">
        {history && !user ? (
          <button onClick={login}>登录查看私人回答</button>
        ) : (
          status
        )}
      </p>
      {answer && <div className="answer">{answer}</div>}
      {answerID && (
        <div className="line wrap">
          {refs.map((c) => (
            <button key={c.number} onClick={() => locate(c)}>
              出处 {c.number} · {c.heading || "原文"}
            </button>
          ))}
          <button onClick={() => navigator.clipboard.writeText(answer)}>
            <Copy />
            复制
          </button>
          <Link to={"?answer=" + answerID}>回答链接</Link>
        </div>
      )}
      {selected && bytes && (
        <details open>
          <summary>核对原文 · 版本 {doc.version}</summary>
          <pre>
            {new TextDecoder().decode(bytes.slice(0, selected.start))}
            <mark id="source">{selected.text}</mark>
            {new TextDecoder().decode(bytes.slice(selected.end))}
          </pre>
        </details>
      )}
    </section>
  );
}
export function Reader({ id }: { id: string }) {
  const { user } = useSession(),
    [visit] = useState(op);
  const article = useData<Draft>("articles/" + id, 0, visit),
    doc = article.value;
  const summary = useData<{ summary: string; state: string; version: number }>(
    "articles/" + id + "/summary",
    doc?.version,
  );
  const author = useData<User>(doc ? "users/" + doc.author_id : "");
  useEffect(() => {
    const refresh = () => {
      if (!document.hidden) article.reload();
    };
    const timer = setInterval(refresh, 30000);
    window.addEventListener("focus", refresh);
    return () => {
      clearInterval(timer);
      window.removeEventListener("focus", refresh);
    };
  }, [id]);
  if (!doc)
    return (
      <section className="panel">
        <Status {...article} />
      </section>
    );
  const u = author.value;
  return (
    <>
      <article className="panel">
        <div className="line wrap">
          {doc.content.tags.map((t, i) => (
            <Link
              className="tag"
              to={"/search?tag=" + encodeURIComponent(t)}
              key={i}
            >
              {t}
            </Link>
          ))}
        </div>
        <h1>{doc.content.title}</h1>
        <div className="line wrap">
          <Link className="line author" to={"/u/" + doc.author_id}>
            <Avatar name={u?.nickname || "作"} src={u?.avatar} />
            {u?.nickname}
          </Link>
          <time className="grow">
            {date(doc.saved_at)} · 版本 {doc.version}
          </time>
          {user?.id === doc.author_id ? (
            <Link to={"/edit/" + id}>编辑文章</Link>
          ) : (
            <Follow id={doc.author_id} />
          )}
        </div>
        <details className="summary">
          <summary>AI 摘要</summary>
          {summary.error ||
            (!summary.value
              ? "加载中…"
              : summary.value.version !== doc.version
                ? "版本已更新，请刷新"
                : summary.value.summary ||
                  (summary.value.state === "pending"
                    ? "摘要准备中"
                    : "摘要暂不可用"))}
        </details>
        <Body html={doc.html} />
        <Actions id={id} />
      </article>
      <Ask key={doc.version} doc={doc} onChange={article.reload} />
      <Comments id={id} />
    </>
  );
}
