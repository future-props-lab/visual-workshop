import { createRequire } from "node:module";
import { fileURLToPath } from "node:url";
import { resolve } from "node:path";
import { spawn } from "node:child_process";
import { mkdir } from "node:fs/promises";
const product = fileURLToPath(new URL("../", import.meta.url));
const output = resolve(product, ".local/project-files-proof");
const core = resolve(product, ".runtime/core-source");
const require = createRequire(product + "/web/package.json");
const { chromium, expect } = require("@playwright/test");
const server = spawn(
  product + "/.runtime/venv/bin/python",
  [
    "-c",
    "from tempfile import TemporaryDirectory\nfrom pathlib import Path\nimport os\nimport uvicorn\nfrom fpl_visual.embedded import prepare\nfrom fpl_visual.gateway import create_app\nwith TemporaryDirectory(prefix='fpl-file-browser-') as directory:\n    root = Path(directory) / 'app'\n    host = prepare(root, 19368)\n    app = create_app(root, port=19368, run_worker=False, web_root=(Path(os.environ['FPL_FILE_TEST_WEB_ROOT']) if os.environ.get('FPL_FILE_TEST_WEB_ROOT') else None), embedded_core=host, launch_secret='isolated-file-browser-secret')\n    uvicorn.run(app, host='127.0.0.1', port=19368, log_level='error')\n",
  ],
  {
    env: {
      ...process.env,
      PYTHONPATH: product + "/python:" + core + "/python",
    },
    stdio: ["ignore", "ignore", "inherit"],
  },
);
let browser;
try {
  for (let i = 0; i < 100; i++) {
    try {
      if ((await fetch("http://127.0.0.1:19368/health")).ok) break;
    } catch {}
    await new Promise((r) => setTimeout(r, 100));
  }
  browser = await chromium.launch({ headless: true, channel: "chrome" });
  const context = await browser.newContext({
    viewport: { width: 1440, height: 960 },
  });
  const base = "http://127.0.0.1:19368";
  const bootstrap = await context.request.post(base + "/__desktop/session", {
    headers: { Origin: base, "x-fpl-launch": "isolated-file-browser-secret" },
  });
  if (!bootstrap.ok()) throw new Error("bootstrap failed");
  const cookies = await context.cookies();
  const csrf = cookies.find((x) => x.name === "dsh_visual_workshop_csrf").value;
  const headers = { Origin: base, "X-CSRF-Token": csrf };
  const project = await (
    await context.request.post(base + "/v1/visual-workshop/projects", {
      headers,
      data: { title: "归档验收项目", kind: "canvas" },
    })
  ).json();
  const resource = await (
    await context.request.post(base + "/v1/core/rpc", {
      headers,
      data: {
        method: "resource.put",
        params: {
          name: "历史文件.txt",
          mime_type: "text/plain",
          data_base64: "aGVsbG8=",
        },
      },
    })
  ).json();
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(base + "/core/legacy-files");
  await expect(page.getByRole("heading", { name: "旧文件整理" })).toBeVisible();
  await expect(
    page.getByRole("checkbox", { name: "选择 历史文件.txt" }),
  ).toBeVisible();
  await page.getByRole("combobox").selectOption(project.id);
  await page.getByRole("checkbox", { name: "选择 历史文件.txt" }).check();
  await page.getByRole("button", { name: "归档到项目" }).click();
  await expect(
    page.getByRole("checkbox", { name: "选择 历史文件.txt" }),
  ).toHaveCount(0);
  await page.getByRole("link", { name: "在文件库查看项目附件" }).click();
  await expect(page.getByText("历史文件.txt", { exact: false })).toBeVisible();
  await expect(
    page.getByRole("button", { name: "文件管理", exact: true }),
  ).toHaveCount(0);
  await mkdir(output, { recursive: true });
  await page.screenshot({
    path: output + "/project-files.png",
    fullPage: true,
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.screenshot({
    path: output + "/project-files-narrow.png",
    fullPage: true,
  });
  await page.getByRole("button", { name: "移除项目关联" }).click();
  await expect(page.getByText("没有匹配的文件。")).toBeVisible();
  await page.goto(
    base + "/apps/visual-workshop/projects/" + project.id + "/canvas",
  );
  await expect(page.getByRole("link", { name: "项目文件", exact: true })).toHaveCount(0);
  await page.goto(base + "/core/files?project=" + project.id);
  await expect(page.getByRole("heading", { name: "文件库", exact:true })).toBeVisible();
  await page.getByLabel("上传项目附件").setInputFiles({
    name: "新附件.txt",
    mimeType: "text/plain",
    buffer: Buffer.from("new attachment"),
  });
  await expect(page.getByText("新附件.txt", { exact: true })).toBeVisible();
  await page.setViewportSize({ width: 1440, height: 960 });
  await page.screenshot({
    path: output + "/project-files.png",
    fullPage: true,
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.screenshot({
    path: output + "/project-files-narrow.png",
    fullPage: true,
  });
  await page.goto(base + "/core/legacy-files");
  await expect(page.getByRole("heading", { name: "旧文件整理" })).toBeVisible();
  await expect(
    page.getByRole("checkbox", { name: "选择 历史文件.txt" }),
  ).toBeVisible();
  if (errors.length) throw new Error(errors.join("\n"));
  console.log(
    "Browser passed: archive, project view, original preservation, removed editor shortcut, unified library upload, reference removal, old URL, wide/narrow screenshots.",
  );
} finally {
  if (browser) await browser.close();
  server.kill("SIGTERM");
}
