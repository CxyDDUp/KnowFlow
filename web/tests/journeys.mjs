import { chromium } from "playwright";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import ffmpeg from "@ffmpeg-installer/ffmpeg";
import fs from "node:fs";
const [base, width, stage, id] = process.argv.slice(2);
const browser = await chromium.launch();
const options = {
  viewport: { width: +width, height: width === "390" ? 844 : 940 },
  locale: "zh-CN",
};
const issues = [];
const btn = (p, name) => p.getByRole("button", { name, exact: true });
const go = (p, name) =>
  p.getByRole("link", { name, exact: true }).first().click();
const label = (p, name) => p.getByLabel(name, { exact: true });
const text = (p, t) => p.getByText(t, { exact: true }).first().waitFor();
const snap = async (p, name) => {
  await p.waitForTimeout(350);
  assert(
    await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
  );
  await p.screenshot({ path: "bin/" + name + "-" + width + ".png" });
};
const name = "林舟" + width,
  title = "游标分页的边界与实践 · " + width;
const content =
  "## 分页大小\n列表默认每页 20 条。使用稳定游标可以避免重复翻页。\n\n## 版本校验\n更新文章时保留公开版本，直到发布新内容。";
const contexts = [];
async function account(username, register) {
  const context = await browser.newContext(options);
  contexts.push(context);
  const p = await context.newPage();
  p.setDefaultTimeout(12000);
  p.on("pageerror", (e) => issues.push(e.message));
  await p.goto(base);
  await btn(p, "登录").click();
  const dlg = p.getByRole("dialog");
  if (register) await btn(dlg, "创建新账号").click();
  await label(dlg, "用户名").fill(username);
  const password = "Example-Only-123";
  await label(dlg, "密码").fill(password);
  if (register) await label(dlg, "确认密码").fill(password);
  await btn(dlg, register ? "注册并登录" : "登录").click();
  await btn(p, "写文章").waitFor();
  return p;
}
try {
  const a = await account(name, stage === "publish");
  if (stage === "publish") {
    await btn(a, "写文章").click();
    await label(a, "文章标题").fill(title);
    await label(a, "正文").fill(content);
    await a.getByPlaceholder("用逗号分隔", { exact: false }).fill("Go，数据库");
    const file = a.locator("input[type=file]");
    const frame = Buffer.from(
      await a.evaluate(() => {
        const c = document.createElement("canvas");
        c.width = 640;
        c.height = 160;
        const ctx = c.getContext("2d");
        ctx.fillStyle = "#154f4c";
        ctx.fillRect(0, 0, 640, 160);
        ctx.fillStyle = "#daf9ed";
        ctx.font = "28px sans-serif";
        ctx.fillText("01    →    20       /       21    →    40", 90, 94);
        return c.toDataURL().split(",")[1];
      }),
      "base64",
    );
    await file.setInputFiles(
      ["a", "b"].map((n) => ({
        name: n + ".png",
        mimeType: "image/png",
        buffer: frame,
      })),
    );
    await a.getByText("已插入", { exact: true }).nth(1).waitFor();
    await btn(a, "设为封面").first().click();
    await file.setInputFiles({
      name: "bad.mp4",
      mimeType: "video/mp4",
      buffer: frame,
    });
    await a.getByText(/文件校验失败/).waitFor();
    assert((await label(a, "正文").inputValue()).includes(content));
    await btn(a, "移除").click();
    const clip = "bin/test-" + width + ".mp4";
    execFileSync(ffmpeg.path, [
      "-v",
      "error",
      "-y",
      "-f",
      "lavfi",
      "-i",
      "color=c=0x156259:s=320x180:d=1",
      "-an",
      "-c:v",
      "libx264",
      "-pix_fmt",
      "yuv420p",
      clip,
    ]);
    await file.setInputFiles(clip);
    await a.getByText("已插入", { exact: true }).nth(2).waitFor();
    await btn(a, "保存").click();
    await a
      .getByText(/已保存/)
      .first()
      .waitFor();
    await snap(a, "editor");
    await btn(a, "预览").click();
    await a.locator(".prose video").waitFor();
    await btn(a, "发布").evaluate((b) => {
      b.click();
      b.click();
    });
    await a.waitForURL("**/a/*");
    fs.writeFileSync(
      "bin/article-" + width,
      new URL(a.url()).pathname.split("/").pop(),
    );
  } else {
    const r = await account("小雨" + width, true);
    await r.locator(".story").filter({ hasText: title }).first().waitFor();
    await snap(r, "discover");
    await label(r, "搜索文章").fill("游标分页");
    await label(r, "搜索文章").press("Enter");
    await r.locator("main .story mark").first().waitFor();
    await r.locator("main .story").filter({ hasText: title }).first().click();
    await btn(r, "关注").click();
    await btn(r, "已关注").waitFor();
    await r.goto(base + "/?channel=following");
    await r.locator("main .story").filter({ hasText: title }).first().click();
    await btn(r, "已关注").waitFor();
    await btn(r, "点赞 0").click();
    await btn(r, "已赞 1").waitFor();
    await btn(r, "收藏 0").click();
    await btn(r, "已收藏 1").waitFor();
    await r.reload();
    await btn(r, "已收藏 1").waitFor();
    await label(r, "问题").fill("每页显示多少条？");
    await btn(r, "提问").click();
    const link = await r
      .getByRole("link", { name: "回答链接" })
      .getAttribute("href");
    await r.getByRole("button", { name: /出处/ }).first().click();
    await text(r, "默认每页 20 条。");
    assert.match(await r.locator("#source").innerText(), /20 条/);
    await r
      .locator("#source")
      .evaluate((el) => el.scrollIntoView({ block: "center" }));
    await snap(r, "citation");
    await label(r, "评论").fill("游标会过期吗？");
    await btn(r, "发表评论").click();
    await text(r, "游标会过期吗？");
    await go(a, "消息");
    await a
      .getByRole("button", { name: /评论了/ })
      .first()
      .click();
    await btn(a, "回复").first().click();
    await label(a, "评论").fill("会，请重新加载第一页。");
    await btn(a, "发表评论").click();
    await text(a, "会，请重新加载第一页。");
    await go(r, "消息");
    await r
      .getByRole("button", { name: /回复了你/ })
      .first()
      .click();
    await text(r, "会，请重新加载第一页。");
    await go(a, "编辑文章");
    await label(a, "正文").fill(content + "\n\n第二版补充说明");
    await btn(a, "保存").click();
    await a
      .getByText(/已保存/)
      .first()
      .waitFor();
    await r.reload();
    await text(r, "分页大小");
    assert.equal(await r.getByText("第二版补充说明").count(), 0);
    await btn(a, "发布").click();
    await text(a, "第二版补充说明");
    const saved = new URL(link, base + "/a/" + id).href;
    await r.goto(saved);
    await r.getByText(/文章版本已变更/).waitFor();
    await go(a, "编辑文章");
    await btn(a, "撤回文章").click();
    await a
      .getByText(/已撤回/)
      .first()
      .waitFor();
    await r.goto(saved);
    await r
      .getByText(/内容不可用/)
      .first()
      .waitFor();
    await go(r, "收藏");
    await text(r, "内容不可用");
    await go(r, "消息");
    await r
      .getByText(/内容不可用/)
      .first()
      .waitFor();
    await r.goto(base + "/search?q=" + encodeURIComponent(title));
    await r.locator(".end").first().waitFor();
    assert.equal(
      await r.locator(".story").filter({ hasText: title }).count(),
      0,
    );
    await btn(a, "发布").click();
    await text(a, "第二版补充说明");
    await r.goto(base + "/a/" + id);
    await btn(r, "已赞 1").waitFor();
    await go(r, "设置");
    await btn(r, "退出全部设备").click();
    await btn(r, "登录").waitFor();
  }
  assert.deepEqual(issues, []);
} catch (e) {
  for (const [i, c] of contexts.entries()) {
    const p = c.pages()[0];
    console.log(
      "page",
      i,
      new URL(p.url()).pathname,
      (
        await p
          .locator("main")
          .innerText()
          .catch(() => "")
      ).slice(0, 350),
      issues,
    );
    await p.screenshot({ path: "bin/failure-" + i + ".png" });
  }
  throw e;
} finally {
  for (const c of contexts) await c.close();
  await browser.close();
}
