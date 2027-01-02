import {
  useState,
  useRef,
  useEffect,
  type Dispatch,
  type SetStateAction,
} from "react";
import { Link, useNavigate } from "react-router-dom";
import { FilePenLine, ImagePlus } from "lucide-react";
import DOMPurify from "dompurify";
import {
  api,
  date,
  Failure,
  message,
  op,
  raw,
  useData,
  type Draft,
  type Content,
} from "./api";
import { List, Status } from "./shared";
type Row = Draft & { title: string };
const states: Record<string, string> = {
  draft: "草稿",
  published: "已发布",
  withdrawn: "已撤回",
};
export function Create() {
  const nav = useNavigate(),
    [busy, set] = useState(false),
    [err, fail] = useState("");
  const [operation_id, renew] = useState(op);
  return (
    <>
      <button
        className="primary"
        disabled={busy}
        onClick={async () => {
          set(true);
          try {
            const result = await api<Draft>("me/articles", "POST", {
              operation_id,
              content: {},
            });
            renew(op());
            set(false);
            fail("");
            nav("/edit/" + result.id);
          } catch (e) {
            fail(message(e));
            set(false);
          }
        }}
      >
        <FilePenLine />
        写文章
      </button>
      {err && <small role="alert">{err}</small>}
    </>
  );
}
export function Studio() {
  return (
    <section className="panel">
      <div className="line">
        <h1 className="grow">创作中心</h1>
        <Create />
      </div>
      <List<Row> path="me/articles" empty="写下第一篇文章，草稿只对自己可见。">
        {(d) => (
          <Link className="row" to={"/edit/" + d.id}>
            <strong className="grow">{d.title || "未命名草稿"}</strong>
            <small>{states[d.state]}</small>
            <time>{date(d.saved_at)}</time>
          </Link>
        )}
      </List>
    </section>
  );
}
export function Body({
  html,
  privateView = false,
}: {
  html: string;
  privateView?: boolean;
}) {
  const el = useRef<HTMLDivElement>(null);
  const [error, set] = useState("");
  useEffect(() => {
    const root = el.current!,
      urls: string[] = [];
    const ctl = new AbortController();
    root.innerHTML = DOMPurify.sanitize(html, {
      USE_PROFILES: { html: true },
      FORBID_TAGS: ["form", "style", "iframe"],
      FORBID_ATTR: ["style"],
    });
    root.querySelectorAll("a,img").forEach(async (node) => {
      const path = node.getAttribute("src") || node.getAttribute("href") || "";
      if (!/^\/api\/v1\/media\/\d+$/.test(path)) return;
      const video = node.tagName === "A" && node.textContent === "视频";
      if (privateView)
        node.removeAttribute(node.tagName === "A" ? "href" : "src");
      try {
        let target = path;
        if (privateView) {
          const blob = await (
            await raw("me/" + path.slice(8), "GET", undefined, {}, ctl.signal)
          ).blob();
          if (ctl.signal.aborted) return;
          target = URL.createObjectURL(blob);
          urls.push(target);
        }
        if (video) {
          const player = document.createElement("video");
          player.controls = true;
          player.playsInline = true;
          player.src = target;
          node.replaceWith(player);
        } else node.setAttribute(node.tagName === "A" ? "href" : "src", target);
      } catch {
        if (!ctl.signal.aborted) set("部分媒体暂时无法预览");
      }
    });
    return () => {
      ctl.abort();
      urls.forEach((url) => URL.revokeObjectURL(url));
    };
  }, [html, privateView]);
  return (
    <>
      <div className="prose" ref={el} />
      {error && <small>{error}</small>}
    </>
  );
}
function Upload({
  file,
  id,
  edit,
  remove,
  complete,
}: {
  file: File;
  id: string;
  edit: Dispatch<SetStateAction<Content>>;
  remove: () => void;
  complete: () => void;
}) {
  const [status, set] = useState("等待上传"),
    [path, done] = useState(""),
    [attempt, retry] = useState(0);
  const [failed, fail] = useState(false);
  const active = useRef<AbortController | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    active.current = ctl;
    const signal = ctl.signal;
    async function run() {
      fail(false);
      const video = file.type === "video/mp4";
      if (
        !file.size ||
        file.size > (video ? 200 : 10) * 1024 * 1024 ||
        (!video &&
          !["image/png", "image/jpeg", "image/webp"].includes(file.type))
      )
        throw Error("不支持该格式或文件过大");
      set("计算校验值…");
      const sha256 = Array.from(
        new Uint8Array(
          await crypto.subtle.digest("SHA-256", await file.arrayBuffer()),
        ),
        (b) => b.toString(16).padStart(2, "0"),
      ).join("");
      const ticket = await api<{ id: string; upload_url: string }>(
        "me/articles/" + id + "/uploads",
        "POST",
        { mime: file.type, size: file.size, sha256 },
        {},
        signal,
      );
      await new Promise<void>((resolve, reject) => {
        signal.throwIfAborted();
        const x = new XMLHttpRequest();
        x.open("PUT", ticket.upload_url);
        x.setRequestHeader("Content-Type", file.type);
        x.upload.onprogress = (e) =>
          set(Math.round((100 * e.loaded) / file.size) + "%");
        x.onerror =
          x.ontimeout =
          x.onabort =
            () => reject(Error("上传失败，请检查连接"));
        x.onload = () =>
          x.status >= 200 && x.status < 300
            ? resolve()
            : reject(Error("上传地址失效"));
        x.timeout = 180000;
        signal.addEventListener("abort", () => x.abort(), { once: true });
        x.send(file);
      });
      set("正在校验…");
      const { path } = await api<{ path: string }>(
        "me/media/" + ticket.id + "/complete",
        "POST",
        undefined,
        {},
        signal,
      );
      if (signal.aborted) return;
      done(path);
      complete();
      set("已插入");
      edit((d) => ({
        ...d,
        markdown:
          d.markdown +
          "\n\n" +
          (video ? "[视频]" : "![配图]") +
          "(" +
          path +
          ")\n",
      }));
    }
    run().catch((e) => {
      if (!signal.aborted) {
        set(message(e));
        fail(true);
      }
    });
    return () => ctl.abort();
  }, [attempt, file, id, edit]);
  return (
    <div className="row wrap">
      <span>{file.name}</span>
      <small role="status">{status}</small>
      {path ? (
        file.type !== "video/mp4" && (
          <button onClick={() => edit((d) => ({ ...d, cover: path }))}>
            设为封面
          </button>
        )
      ) : failed ? (
        <>
          <button onClick={() => retry((n) => n + 1)}>重试</button>
          <button onClick={remove}>移除</button>
        </>
      ) : (
        <button
          onClick={() => {
            active.current?.abort();
            set("已取消");
            fail(true);
          }}
        >
          取消
        </button>
      )}
    </div>
  );
}
export function Editor({ id }: { id: string }) {
  const init = useData<Draft>("me/articles/" + id);
  return init.value ? <Write initial={init.value} /> : <Status {...init} />;
}
function Write({ initial }: { initial: Draft }) {
  const nav = useNavigate(),
    base = "me/articles/" + initial.id;
  const [doc, edit] = useState(initial.content),
    [saved, update] = useState(initial);
  const [busy, wait] = useState(false),
    [err, fail] = useState(""),
    [conflict, compare] = useState<Draft>();
  const [preview, show] = useState<string>(),
    [history, select] = useState<Draft>();
  const [files, setFiles] = useState<
    { key: string; file: File; ready?: boolean }[]
  >([]);
  const pending = files.some((f) => !f.ready);
  const dirty = JSON.stringify(doc) !== JSON.stringify(saved.content);
  const lock = useRef(false),
    previous = useRef({ signature: "", id: op() });
  const badTitle = Array.from(doc.title).length > 120;
  const badTags =
    doc.tags.length > 5 || doc.tags.some((t) => Array.from(t).length > 64);
  const badText = new Blob([doc.markdown]).size > 1048576;
  async function perform(action: string) {
    if (lock.current || conflict) return;
    if (action === "publish" && (!doc.title.trim() || !doc.markdown.trim()))
      return fail("发布前请填写标题和正文");
    if (badTitle || badTags || badText) return fail("请先修改标记的字段");
    if (action === "delete" && !confirm("删除后无法恢复，确定删除这篇文章？"))
      return;
    if (action === "restore" && !confirm("确定将该快照恢复为新的公开版本？"))
      return;
    lock.current = true;
    wait(true);
    fail("");
    async function send(path: string, revision: number, data: object) {
      const signature = JSON.stringify([path, revision, data]);
      if (previous.current.signature !== signature)
        previous.current = { signature, id: op() };
      return api<Draft>(base + path, path ? "POST" : "PUT", {
        ...data,
        revision,
        operation_id: previous.current.id,
      });
    }
    try {
      let current = saved;
      if (dirty) {
        const snapshot = doc;
        current = {
          ...saved,
          ...(await send("", saved.revision, { content: snapshot })),
          content: snapshot,
        };
        update(current);
      }
      if (action) {
        const change = await send(
          "/" + action,
          current.revision,
          action === "delete"
            ? { confirm: true }
            : action === "restore"
              ? { source_version: history!.version }
              : {},
        );
        if (action === "publish" || action === "restore")
          nav("/a/" + initial.id);
        else if (action === "delete") nav("/studio");
        else update({ ...current, ...change });
      }
    } catch (e) {
      fail(message(e));
      if (e instanceof Failure && e.status === 409) {
        try {
          compare(await api<Draft>(base));
        } catch (ex) {
          fail(message(ex));
        }
      }
    } finally {
      lock.current = false;
      wait(false);
    }
  }
  const save = useRef(() => {});
  save.current = () => {
    if (dirty && !err) void perform("");
  };
  useEffect(() => {
    const timer = setInterval(() => save.current(), 10000);
    return () => clearInterval(timer);
  }, []);
  useEffect(() => {
    if (!dirty) return;
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = true;
    };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);
  const patch = (v: Partial<Content>) => {
    edit((d) => ({ ...d, ...v }));
    fail("");
  };
  return (
    <section className="panel editor">
      <div className="line wrap">
        <Link to="/studio">创作中心</Link>
        <small className="grow" role="status">
          {busy
            ? "正在提交…"
            : dirty
              ? "有未保存修改"
              : states[saved.state] + " · 已保存 " + date(saved.saved_at)}
        </small>
        <button disabled={busy} onClick={() => perform("")}>
          保存
        </button>
        <button
          disabled={busy || pending}
          onClick={async () => {
            if (preview !== undefined) return show(undefined);
            setFiles([]);
            try {
              show(
                (
                  await api<{ html: string }>("me/preview", "POST", {
                    markdown: doc.markdown,
                  })
                ).html,
              );
            } catch (e) {
              fail(message(e));
            }
          }}
        >
          {preview === undefined ? "预览" : "编辑"}
        </button>
        <button
          className="primary"
          disabled={busy || !!conflict || pending}
          onClick={() => perform("publish")}
        >
          发布
        </button>
      </div>
      <p role="alert">{err}</p>
      {conflict && (
        <aside className="conflict">
          <h3>服务器上的草稿已更新</h3>
          <p>本页输入仍在下方，重新载入将替换本页内容。</p>
          <pre>{JSON.stringify(conflict.content, null, 2)}</pre>
          <button
            onClick={() =>
              navigator.clipboard.writeText(JSON.stringify(doc, null, 2))
            }
          >
            复制本页内容
          </button>
          <button
            onClick={() => {
              edit(conflict.content);
              update(conflict);
              compare(undefined);
              fail("");
              show(undefined);
            }}
          >
            重新载入
          </button>
        </aside>
      )}
      {preview !== undefined ? (
        <>
          <h1>{doc.title}</h1>
          <Body html={preview} privateView />
        </>
      ) : (
        <>
          <input
            aria-label="文章标题"
            className="title"
            placeholder="输入文章标题"
            value={doc.title}
            onChange={(e) => patch({ title: e.target.value })}
          />
          {badTitle && <small role="alert">标题最多 120 个字符</small>}
          <textarea
            aria-label="正文"
            className="sheet"
            value={doc.markdown}
            onChange={(e) => patch({ markdown: e.target.value })}
            placeholder="开始写作，支持 Markdown…"
          />
          {badText && <small role="alert">正文超过 1 MiB</small>}
          <div className="line wrap">
            <label className="upload">
              <ImagePlus />
              插入图片或视频
              <input
                type="file"
                multiple
                accept="image/png,image/jpeg,image/webp,video/mp4"
                onChange={(e) => {
                  const f = Array.from(e.target.files || []);
                  setFiles((prev) => [
                    ...prev,
                    ...f.map((file) => ({ file, key: op() })),
                  ]);
                  e.target.value = "";
                }}
              />
            </label>
            <small>图片 10 MiB 以内 · MP4 200 MiB 以内</small>
          </div>
          {files.map((f) => (
            <Upload
              key={f.key}
              file={f.file}
              id={initial.id}
              edit={edit}
              complete={() =>
                setFiles((old) =>
                  old.map((row) =>
                    row.key === f.key ? { ...row, ready: true } : row,
                  ),
                )
              }
              remove={() =>
                setFiles((old) => old.filter((x) => x.key !== f.key))
              }
            />
          ))}
          <label>
            标签
            <input
              placeholder="用逗号分隔，最多 5 个"
              defaultValue={doc.tags.join("，")}
              key={conflict?.revision}
              onChange={(e) =>
                patch({
                  tags: e.target.value
                    .split(/[,，]/)
                    .map((t) => t.trim())
                    .filter(Boolean),
                })
              }
            />
          </label>
          {badTags && <small role="alert">最多 5 个标签，每个最多 64 字</small>}
          <label>
            封面
            <input
              value={doc.cover}
              placeholder="上传后选择设为封面，或填入 HTTPS 地址"
              onChange={(e) => patch({ cover: e.target.value })}
            />
          </label>
        </>
      )}
      <hr />
      <div className="line">
        <h3 className="grow">发布历史</h3>
        {saved.state === "published" ? (
          <button disabled={busy} onClick={() => perform("withdraw")}>
            撤回文章
          </button>
        ) : (
          <button disabled={busy} onClick={() => perform("delete")}>
            删除文章
          </button>
        )}
      </div>
      <List<Row> path={base + "/versions"} empty="发布后将在这里保留历史版本">
        {(r) => (
          <button
            className="row"
            onClick={async () => {
              try {
                select(await api<Draft>(base + "/versions/" + r.version));
              } catch (e) {
                fail(message(e));
              }
            }}
          >
            版本 {r.version} · {r.title} · {date(r.saved_at)}
          </button>
        )}
      </List>
      {history && (
        <div className="conflict">
          <h2>{history.content.title}</h2>
          <Body html={history.html} privateView />
          <button disabled={busy} onClick={() => perform("restore")}>
            恢复并发布版本 {history.version}
          </button>
        </div>
      )}
    </section>
  );
}
