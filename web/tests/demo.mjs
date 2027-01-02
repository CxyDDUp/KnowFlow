// This recorder accepts only the local demo origin. It never types credentials
// into a recorded page. Authenticate before starting each recording context.
import { chromium } from "playwright";
import fs from "node:fs";
import { execFileSync } from "node:child_process";
import ffmpeg from "@ffmpeg-installer/ffmpeg";
import assert from "node:assert/strict";
const base = "https://127.0.0.1:8443";
const browser = await chromium.launch();
const files = [];
async function record(username, run) {
  const bootstrap = await browser.newContext({ ignoreHTTPSErrors: true });
  const res = await bootstrap.request.post(base + "/api/v1/auth/login", {
    data: {
      username,
      password: fs.readFileSync(".local/demo-password", "utf8"),
    },
  });
  assert.equal(res.status(), 200);
  const state = await bootstrap.storageState();
  await bootstrap.close();
  const size = { width: 1280, height: 800 };
  const ctx = await browser.newContext({
    viewport: size,
    locale: "zh-CN",
    ignoreHTTPSErrors: true,
    storageState: state,
    recordVideo: { dir: "bin/video", size },
  });
  const p = await ctx.newPage();
  p.setDefaultTimeout(12000);
  const pause = async (ms = 1400) => p.waitForTimeout(ms);
  const click = async (role, name) => {
    await p.getByRole(role, { name, exact: true }).first().click();
    await pause();
  };
  try {
    await p.goto(base);
    await p.locator("main .story").first().waitFor();
    await pause(2100);
    await run(p, pause, click);
    files.push(await p.video().path());
  } finally {
    await ctx.close();
  }
}
const title = "如何检查文章的发布版本";
try {
  await record("林舟", async (p, pause, click) => {
    await click("button", "写文章");
    await p.getByLabel("文章标题").pressSequentially(title, { delay: 115 });
    await p
      .getByLabel("正文", { exact: true })
      .pressSequentially(
        "## 修改草稿\n正在编辑的草稿仅对作者可见。\n\n## 发布新版\n点击发布后，读者才能看到新内容。原有链接仍然有效。",
        { delay: 62 },
      );
    await p.getByPlaceholder(/用逗号分隔/).fill("写作，实践");
    await click("button", "保存");
    await click("button", "预览");
    await click("button", "发布");
    await p.waitForURL("**/a/*");
    await pause(1700);
  });
  await record("小雨", async (p, pause, click) => {
    await p.locator("main .story").filter({ hasText: title }).first().click();
    await pause();
    await click("button", "关注");
    await click("button", "点赞 0");
    await click("button", "收藏 0");
    await p.getByLabel("评论", { exact: true }).scrollIntoViewIfNeeded();
    await p
      .getByLabel("评论", { exact: true })
      .pressSequentially("撤回之后，旧链接还能打开吗？", { delay: 110 });
    await click("button", "发表评论");
    await p
      .getByText("撤回之后，旧链接还能打开吗？", { exact: true })
      .waitFor();
    await pause(1700);
    await p.locator(".side").getByText("收藏", { exact: true }).click();
    await pause(1800);
  });
  await record("林舟", async (p, pause, click) => {
    await p.locator(".side").getByText("消息", { exact: true }).click();
    await pause(1800);
    await p
      .getByRole("button", { name: /评论了/ })
      .first()
      .click();
    await pause();
    await click("button", "回复");
    await p
      .getByLabel("评论", { exact: true })
      .pressSequentially("撤回后旧链接会提示内容不可用。", { delay: 94 });
    await click("button", "发表评论");
    await p
      .getByText("撤回后旧链接会提示内容不可用。", { exact: true })
      .waitFor();
    await p.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
    await pause(2200);
  });
} finally {
  await browser.close();
}
fs.writeFileSync(
  "bin/video/list.txt",
  files.map((f) => "file '" + f + "'").join("\n"),
);
execFileSync(ffmpeg.path, [
  "-loglevel",
  "error",
  "-y",
  "-f",
  "concat",
  "-safe",
  "0",
  "-i",
  "bin/video/list.txt",
  "-c:v",
  "libx264",
  "-an",
  "-pix_fmt",
  "yuv420p",
  "-crf",
  "22",
  "-movflags",
  "+faststart",
  "docs/demo.mp4",
]);
console.log("PASS: recorded 3 browser sessions");
