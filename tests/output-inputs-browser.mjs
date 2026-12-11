import assert from "node:assert/strict";
import { spawn, execFileSync } from "node:child_process";
import { mkdir } from "node:fs/promises";
import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";

const product = fileURLToPath(new URL("../", import.meta.url));
const require = createRequire(product + "web/package.json");
const { chromium, expect } = require("@playwright/test");
const output = product + ".local/output-inputs-proof";
let log = "", base, browser;
const server = spawn(product + ".runtime/venv/bin/python", ["-c", `
from tempfile import TemporaryDirectory
from pathlib import Path
import socket, uvicorn
from fpl_visual.embedded import prepare
from fpl_visual.gateway import create_app
with TemporaryDirectory(prefix='fpl-output-inputs-') as directory:
    listener = socket.socket()
    listener.bind(('127.0.0.1', 0))
    port = listener.getsockname()[1]
    root = Path(directory) / 'app'
    host = prepare(root, port)
    app = create_app(root, port=port, run_worker=False, embedded_core=host, launch_secret='isolated-output-inputs')
    print(f'PROOF_BASE=http://127.0.0.1:{port}', flush=True)
    uvicorn.Server(uvicorn.Config(app, log_level='error')).run(sockets=[listener])
`], { env: { ...process.env, PYTHONPATH: product + "python:" + product + ".runtime/core-source/maintenance/reference-python" }, stdio: ["ignore", "pipe", "pipe"] });
server.stdout.on("data", chunk => { log += chunk; });
server.stderr.on("data", chunk => { log += chunk; });
try {
  await expect.poll(async () => {
    if (server.exitCode !== null) throw new Error(log);
    base = log.match(/PROOF_BASE=(http:\/\/127\.0\.0\.1:\d+)/)?.[1];
    try { return base && (await fetch(base + "/health")).ok; } catch { return false; }
  }, { timeout: 20000 }).toBe(true);
  browser = await chromium.launch({ headless: true, channel: "chrome" });
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 } });
  await context.tracing.start({ screenshots: true, snapshots: true });
  const login = await context.request.post(base + "/__desktop/session", { headers: { Origin: base, "x-fpl-launch": "isolated-output-inputs" } });
  assert(login.ok(), await login.text());
  const csrf = (await context.cookies()).find(item => item.name === "dsh_visual_workshop_csrf").value;
  const headers = { Origin: base, "X-CSRF-Token": csrf };
  async function mutate(method, path, options) {
    const response = await context.request[method](base + path, { headers, ...options });
    assert(response.ok(), await response.text());
    return response.json();
  }
  const project = await mutate("post", "/v1/visual-workshop/projects", { data: { title: "输出与输入版本联动验收", kind: "canvas" } });
  const root = "/v1/visual-workshop/projects/" + project.id;
  const png = color => execFileSync(product + ".runtime/venv/bin/python", ["-c", `from PIL import Image; import sys; Image.new('RGB',(320,180),'${color}').save(sys.stdout.buffer,format='PNG')`]);
  const colors = ["#346a9e", "#a66543"];
  let canvas = { revision: 0 };
  for (const [index, color] of colors.entries()) canvas = await mutate("post", root + "/node-uploads", { multipart: {
    expected_revision: canvas.revision,
    file: { name: `参考素材${index + 1}.png`, mimeType: "image/png", buffer: png(color) },
  } });
  const sources = structuredClone(canvas.nodes);
  const target = { id: "target", kind: "image", title: "联动测试镜头", position: { x: 0, y: 0 }, generation_draft: {
    prompt: "版本 A：蓝色角色走向木屋", reference_asset_ids: [sources[0].asset_id],
    active_prompt_version_id: "work", prompt_versions: [{ id: "work", name: "当前输入", prompt: "版本 A：蓝色角色走向木屋" }],
  } };
  canvas = await mutate("put", root + "/canvas", { data: { expected_revision: canvas.revision, nodes: [target, ...sources], edges: [] } });
  for (const [index, color] of colors.entries()) {
    if (index) {
      canvas.nodes[0].generation_draft.prompt = "版本 B：棕色角色停在门前";
      canvas.nodes[0].generation_draft.prompt_versions[0].prompt = canvas.nodes[0].generation_draft.prompt;
      canvas.nodes[0].generation_draft.reference_asset_ids = [sources[1].asset_id];
      canvas = await mutate("put", root + "/canvas", { data: { expected_revision: canvas.revision, nodes: canvas.nodes, edges: [] } });
    }
    canvas = await mutate("post", root + "/nodes/target/output-uploads", { multipart: {
      expected_revision: canvas.revision, file: { name: `输出${index + 1}.png`, mimeType: "image/png", buffer: png(color) },
    } });
  }
  canvas.nodes[0].generation_draft.prompt = "未生成的工作草稿";
  canvas.nodes[0].generation_draft.prompt_versions[0].prompt = "未生成的工作草稿";
  canvas = await mutate("put", root + "/canvas", { data: { expected_revision: canvas.revision, nodes: canvas.nodes, edges: [] } });
  const page = await context.newPage(), errors = [];
  page.on("pageerror", error => errors.push(error.message));
  await page.addInitScript(id => localStorage.setItem(`visual-project-view:${id}`, "board"), project.id);
  await page.goto(base + "/apps/visual-workshop/projects/" + project.id + "/canvas");
  const editor = page.getByRole("textbox", { name: "图片提示词" });
  await expect(editor).toHaveText("未生成的工作草稿", { timeout: 20000 });
  const version = n => page.locator(".board-version-select").filter({ has: page.locator("strong", { hasText: new RegExp(`^v${n}(?:\\s|$)`) }) });
  await version(1).click();
  await expect(editor).toHaveText("版本 A：蓝色角色走向木屋");
  await expect(page.locator(".board-editor").getByRole("button", { name: "参考素材1", exact: true })).toBeVisible();
  await version(2).click();
  await expect(editor).toHaveText("版本 B：棕色角色停在门前");
  await expect(page.locator(".board-editor").getByRole("button", { name: "参考素材2", exact: true })).toBeVisible();
  await version(1).click();
  await editor.fill("基于 A 的新修改");
  await editor.blur();
  await expect.poll(async () => {
    const saved = await (await context.request.get(base + root + "/canvas")).json();
    return saved.nodes[0].generation_draft.prompt;
  }).toBe("基于 A 的新修改");
  const saved = await (await context.request.get(base + root + "/canvas")).json();
  assert.equal(saved.nodes[0].generation_draft.prompt_versions.length, 2);
  assert.equal(saved.nodes[0].generation_draft.prompt_versions[0].prompt, "未生成的工作草稿");
  await version(1).click();
  await expect(editor).toHaveText("版本 A：蓝色角色走向木屋");
  await page.getByRole("button", { name: "返回当前草稿", exact: true }).click();
  await expect(editor).toHaveText("基于 A 的新修改");
  await page.reload();
  await expect(editor).toHaveText("基于 A 的新修改");
  await version(2).click();
  await expect(editor).toHaveText("版本 B：棕色角色停在门前");
  await mkdir(output, { recursive: true });
  for (const theme of ["light", "dark"]) {
    await page.evaluate(theme => document.documentElement.dataset.theme = theme, theme);
    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.screenshot({ path: `${output}/${theme}-wide.png`, fullPage: true });
    await page.setViewportSize({ width: 390, height: 844 });
    await page.screenshot({ path: `${output}/${theme}-narrow.png`, fullPage: true });
    await page.locator(".board-output-panel").scrollIntoViewIfNeeded();
    await page.screenshot({ path: `${output}/${theme}-narrow-output.png`, fullPage: true });
  }
  // Upload while viewing B must bind B, even though the saved working draft is derived from A.
  await page.getByLabel("上传输出版本").setInputFiles({ name: "新上传.png", mimeType: "image/png", buffer: png("#658850") });
  await expect(version(3)).toBeAttached();
  const history = await (await context.request.get(base + root + "/nodes/target/outputs")).json();
  assert.equal(history.items.find(item => item.version === 1).input_revision.draft.prompt, "版本 A：蓝色角色走向木屋");
  assert.equal(history.items.find(item => item.version === 3).input_revision.draft.prompt, "版本 B：棕色角色停在门前");
  assert.deepEqual(errors, []);
  await context.tracing.stop({ path: output + "/trace.zip" });
  console.log("Passed: output/prompt/material switching, derived edits, preserved drafts, reload, uploads from historical inputs, light/dark wide/narrow.");
} finally {
  await browser?.close();
  server.kill("SIGTERM");
}
