import { createContext, useContext, useState, useEffect } from "react";
export interface User {
  id: string;
  username: string;
  nickname: string;
  bio: string;
  avatar: string;
}
export interface Post {
  id: string;
  author_id: string;
  nickname: string;
  title: string;
  excerpt?: string;
  tags?: string[];
  published_at?: string;
  cover?: string;
  highlight?: Record<string, string[]>;
  counts?: { views: number; likes: number; comments: number };
}
export interface Content {
  title: string;
  markdown: string;
  tags: string[];
  cover: string;
}
export interface Draft {
  id: string;
  revision: number;
  version: number;
  state: string;
  saved_at: string;
  content: Content;
  html: string;
  author_id: string;
}
export interface Page<T> {
  items: T[];
  next?: string;
  unread?: number;
  through?: string;
  following?: number;
  followers?: number;
  count?: number;
}
export const Session = createContext<{
  user?: User;
  login: () => void;
  update: (u?: User) => void;
  sync: () => void;
}>({ login() {}, update() {}, sync() {} });
export const useSession = () => useContext(Session);
export const op = () => crypto.randomUUID();
export const date = (s?: string) =>
  s
    ? new Date(s).toLocaleString("zh-CN", {
        month: "short",
        day: "numeric",
        hour: "2-digit",
        minute: "2-digit",
      })
    : "";
let token = "",
  refreshing: Promise<void> | undefined;
const messages: Record<string, string> = {
  username_taken: "该用户名已注册，请换一个",
  invalid_password: "密码应为 10–128 个字符，且两次输入一致",
  unauthorized: "登录已失效，请重新登录",
  not_found: "内容不可用，可能已撤回或删除",
  version_changed: "文章版本已变更，请刷新后重新提问",
  invalid_article: "请检查标题、正文、标签和封面",
  invalid_media: "文件校验失败，请检查文件类型、大小与内容",
  article_conflict: "版本冲突，请对比服务器草稿",
  invalid_cursor: "翻页已过期，请从第一页重新加载",
  invalid_search: "搜索条件无效或已过期，请重新搜索",
  search_unavailable: "搜索服务暂不可用，请稍后重试",
  provider_unavailable: "模型服务暂不可用，仍可阅读原文",
  index_preparing: "正在准备原文索引，请稍后重试",
  quota_exhausted: "今日 AI 额度已用完",
  invalid_avatar: "头像需使用 HTTPS 链接",
  queue_unavailable: "未确认受理，请核对后重试",
  invalid_comment: "评论应为 1–2000 个字符",
};
export class Failure extends Error {
  constructor(
    public status: number,
    public code: string,
    wait?: number,
  ) {
    super(
      status === 429
        ? "操作频繁，请在 " + (wait || 1) + " 秒后重试"
        : messages[code] ||
            (status === 400 ? "请检查输入内容" : "服务暂不可用，请稍后重试"),
    );
  }
}
export const message = (e: unknown) =>
  e instanceof Error ? e.message : "连接失败，请重试";
export function forget() {
  token = "";
}
export async function signin(username: string, password: string) {
  token = (
    await api<{ access_token: string }>("auth/login", "POST", {
      username,
      password,
    })
  ).access_token;
  return api<User>("me");
}
export function refresh() {
  if (!refreshing) {
    const rotate = async () => {
      token = (
        await api<{ access_token: string }>("auth/refresh", "POST", undefined, {
          "X-KnowFlow-Refresh": "1",
        })
      ).access_token;
    };
    refreshing = (
      navigator.locks
        ? navigator.locks.request("knowflow-refresh", rotate)
        : rotate()
    ).finally(() => {
      refreshing = undefined;
    });
  }
  return refreshing;
}
// Never retry a pending write against a different account after a tab switch.
// The API still verifies the signature and validates the session.
function subject(jwt: string): string {
  const data = jwt.split(".")[1].replaceAll("-", "+").replaceAll("_", "/");
  return JSON.parse(atob(data)).sub;
}
export async function raw(
  path: string,
  method = "GET",
  data?: unknown,
  headers: Record<string, string> = {},
  signal?: AbortSignal,
  retry = true,
): Promise<Response> {
  const sent = token;
  const res = await fetch("/api/v1/" + path, {
    method,
    headers: {
      ...(data !== undefined ? { "Content-Type": "application/json" } : {}),
      ...(sent ? { Authorization: "Bearer " + sent } : {}),
      ...headers,
    },
    body: JSON.stringify(data),
    signal,
  });
  if (res.ok) return res;
  if (res.status === 401 && sent && retry && !path.startsWith("auth/")) {
    try {
      if (sent === token) await refresh();
      if (!token || subject(sent) !== subject(token))
        throw new Failure(401, "unauthorized");
    } catch (e) {
      if (e instanceof Failure && e.status === 401) {
        forget();
        window.dispatchEvent(new Event("expired"));
      }
      throw e;
    }
    return raw(path, method, data, headers, signal, false);
  }
  const body = await res.json().catch(() => ({}));
  throw new Failure(res.status, body.error, body.retry_after);
}
export async function api<T = void>(
  ...args: Parameters<typeof raw>
): Promise<T> {
  const r = await raw(...args);
  return r.status === 204 ? (undefined as T) : r.json();
}
export function useData<T>(path: string, rev = 0, visit?: string) {
  const [key, reload] = useState(0);
  const [result, set] = useState<{ path: string; value?: T; error?: string }>({
    path: "",
  });
  useEffect(() => {
    if (!path) {
      set({ path });
      return;
    }
    const ctl = new AbortController();
    api<T>(
      path,
      "GET",
      undefined,
      visit ? { "X-Visit-ID": visit } : {},
      ctl.signal,
    )
      .then((value) => {
        if (!ctl.signal.aborted) set({ path, value });
      })
      .catch((e) => {
        if (!ctl.signal.aborted) set({ path, error: message(e) });
      });
    return () => ctl.abort();
  }, [path, key, rev, visit]);
  return {
    ...(path === result.path ? result : {}),
    reload: () => reload((k) => k + 1),
  };
}
export async function react(
  id: string,
  kind: string,
  active: boolean,
  operation_id: string,
) {
  const get = () => api<{ status: string }>("me/operations/" + operation_id);
  let result;
  try {
    result = await api<{ status: string }>(
      "me/articles/" + id + "/reactions/" + kind,
      "PUT",
      { operation_id, active },
    );
  } catch (err) {
    result = await get().catch(() => {
      throw err;
    });
  }
  for (let i = 0; i < 25 && result.status === "queued"; i++) {
    await new Promise((r) => setTimeout(r, 400));
    result = await get();
  }
  if (!["applied", "superseded"].includes(result.status))
    throw Error("操作尚未确认，请稍后重试");
}
