import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdir } from "node:fs/promises";
import { createRequire } from "node:module";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";

const product = fileURLToPath(new URL("../", import.meta.url));
const output = resolve(product, ".local/project-copies-proof");
const require = createRequire(product + "/web/package.json");
const { chromium, expect } = require("@playwright/test");
const base = "http://127.0.0.1:19371";
const server = spawn(product + "/.runtime/venv/bin/python", ["-c", `
from tempfile import TemporaryDirectory
from pathlib import Path
import uvicorn
from fpl_visual.embedded import prepare
from fpl_visual.gateway import create_app
with TemporaryDirectory(prefix='fpl-project-copies-') as directory:
    root = Path(directory) / 'app'
    host = prepare(root, 19371)
    app = create_app(root, port=19371, run_worker=False, embedded_core=host, launch_secret='isolated-copy-browser')
    uvicorn.run(app, host='127.0.0.1', port=19371, log_level='error')
`], { env: { ...process.env, PYTHONPATH: product + "/python:" + product + "/.runtime/core-source/maintenance/reference-python" },
  stdio: ["ignore", "ignore", "inherit"] });
let browser;
try {
  let ready = false;
  for (let i = 0; i < 100; i++) {
    try { ready = (await fetch(base + "/health")).ok; } catch {}
    if (ready) break;
    await new Promise((done) => setTimeout(done, 100));
  }
  assert(ready, "isolated server starts");
  browser = await chromium.launch({ headless: true, channel: "chrome" });
  const context = await browser.newContext({ viewport: { width: 1440, height: 960 } });
  await context.tracing.start({ screenshots: true, snapshots: true });
  const login = await context.request.post(base + "/__desktop/session", {
    headers: { Origin: base, "x-fpl-launch": "isolated-copy-browser" },
  });
  assert(login.ok(), await login.text());
  const csrf = (await context.cookies()).find((item) => item.name === "dsh_visual_workshop_csrf").value;
  const headers = { Origin: base, "X-CSRF-Token": csrf };
  const response = await context.request.post(base + "/v1/visual-workshop/projects", {
    headers, data: { title: "镜头创作 · 开场", kind: "canvas" },
  });
  assert(response.ok(), await response.text());
  const source = await response.json();
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await page.goto(base + "/apps/visual-workshop/projects");
  await expect(page.getByRole("heading", { name: "我的创作项目" })).toBeVisible();
  await expect(page.getByRole("button", { name: /打开.*项目文件夹/ })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "素材库", exact: true })).toHaveCount(1);
  const initialUrl = page.url();
  let sentRequest;
  let release;
  const gate = new Promise((done) => { release = done; });
  await page.route("**/copies", async (route) => {
    sentRequest = route.request().postDataJSON().request_id;
    await gate;
    await route.continue();
  });
  await page.getByRole("button", { name: `复制“${source.title}”项目设计` }).click();
  await expect(page.getByRole("button", { name: `正在复制“${source.title}”的设计` })).toBeDisabled();
  release();
  await expect(page.locator(".workshop-project-card h2").first()).toHaveText(source.title + "（副本）");
  assert.equal(page.url(), initialUrl);
  await page.unroute("**/copies");
  const projects = await (await context.request.get(base + "/v1/visual-workshop/projects")).json();
  assert.equal(projects.items.length, 2);
  const replay = await context.request.post(base + `/v1/visual-workshop/projects/${source.id}/copies`, {
    headers, data: { request_id: sentRequest },
  });
  assert(replay.ok(), await replay.text());
  assert.equal((await (await context.request.get(base + "/v1/visual-workshop/projects")).json()).items.length, 2);
  await mkdir(output, { recursive: true });
  for (const theme of ["浅色", "深色"]) {
    await page.getByRole("button", { name: theme, exact: true }).click();
    await page.setViewportSize({ width: 1440, height: 960 });
    await page.screenshot({ path: output + `/${theme}-wide.png`, fullPage: true });
    await page.setViewportSize({ width: 390, height: 844 });
    await page.screenshot({ path: output + `/${theme}-narrow.png`, fullPage: true });
    await expect(page.locator(".workshop-project-card").first().getByRole("button", { name: /复制.*项目/ })).toBeVisible();
  }
  await context.tracing.stop({ path: output + "/trace.zip" });
  assert.deepEqual(errors, []);
  console.log("Passed: real copy, pending lock, same-request replay, no navigation, light/dark wide/narrow screenshots.");
} finally {
  await browser?.close();
  server.kill("SIGTERM");
}
