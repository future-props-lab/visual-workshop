import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { spawn, execFileSync } from 'node:child_process';
const require = createRequire(new URL('../web/package.json', import.meta.url));
const { test, expect } = require('@playwright/test');
const product = fileURLToPath(new URL('../', import.meta.url));
let base, server, log = '';

test.beforeAll(async () => {
  server = spawn(product + '.runtime/venv/bin/python', ['-c', `
from tempfile import TemporaryDirectory
from pathlib import Path
import socket, uvicorn
from fpl_visual.embedded import prepare
from fpl_visual.gateway import create_app
with TemporaryDirectory(prefix='fpl-storyboard-library-proof-') as directory:
    listener = socket.socket()
    listener.bind(('127.0.0.1', 0))
    port = listener.getsockname()[1]
    root = Path(directory) / 'app'
    host = prepare(root, port)
    app = create_app(root, port=port, run_worker=False, embedded_core=host, launch_secret='isolated-deletion-proof', web_root=Path('${product}') / '.local/storyboard-library/web')
    print(f'PROOF_BASE=http://127.0.0.1:{port}', flush=True)
    uvicorn.Server(uvicorn.Config(app, log_level='error')).run(sockets=[listener])
`], { env: { ...process.env, PYTHONPATH: product + 'python:' + product + '.runtime/core-source/maintenance/reference-python' }, stdio: ['ignore', 'pipe', 'pipe'] });
  server.stdout.on('data', chunk => { log += chunk; });
  server.stderr.on('data', chunk => { log += chunk; });
  await expect.poll(async () => {
    if (server.exitCode !== null) throw new Error(log);
    base = log.match(/PROOF_BASE=(http:\/\/127\.0\.0\.1:\d+)/)?.[1];
    if (!base) return false;
    try { return (await fetch(base + '/health')).ok; } catch { return false; }
  }, { timeout: 20000 }).toBe(true);
});
test.afterAll(async () => {
  if (server && server.exitCode === null) {
    const exited = new Promise(resolve => server.once('exit', resolve));
    server.kill('SIGTERM'); await exited;
  }
});

test('creates and reloads a reusable storyboard with image and composition notes', async ({ page, context }, info) => {
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  const session = await context.request.post(base + '/__desktop/session', { headers: { Origin: base, 'x-fpl-launch': 'isolated-deletion-proof' } });
  expect(session.ok()).toBe(true);
  await page.goto(base + '/apps/visual-workshop/card-library');
  await page.getByRole('button', { name: '分镜库', exact: true }).click();
  await expect(page.getByText('收藏你的第一张分镜')).toBeVisible();
  await page.getByRole('button', { name: '新建分镜', exact: true }).click();
  const dialog = page.locator('dialog.creative-card-dialog');
  await expect(dialog).toBeVisible();
  await dialog.getByLabel('名称', { exact: true }).fill('腾空斜劈');
  await dialog.getByRole('textbox', { name: '构图说明', exact: true }).fill('低机位仰拍；近处架剑，远处腾空斜劈；简化人形');
  const image = execFileSync(product + '.runtime/venv/bin/python', ['-c', 'from PIL import Image; import sys; Image.new("RGB", (640, 360), "#d68c61").save(sys.stdout.buffer, format="PNG")']);
  await dialog.getByLabel('上传分镜图片', { exact: true }).setInputFiles({ name: '腾空斜劈.png', mimeType: 'image/png', buffer: image });
  await expect(dialog.getByRole('img', { name: '腾空斜劈的采用图', exact: true })).toBeVisible();
  await dialog.getByRole('button', { name: '保存分镜', exact: true }).click();
  await expect(dialog.getByText('有未保存的修改', { exact: true })).toHaveCount(0);
  await dialog.getByRole('tab', { name: '关联', exact: true }).click();
  await expect(dialog.getByRole('button', { name: '选择采用图', exact: true })).toBeVisible();
  await expect(dialog.getByText('3D 模型', { exact: true })).toHaveCount(0);
  await expect(dialog.getByText('剧本绑定', { exact: true })).toHaveCount(0);
  await dialog.getByRole('button', { name: '关闭', exact: true }).click();
  await page.reload();
  await page.getByRole('button', { name: '分镜库', exact: true }).click();
  await page.getByRole('button', { name: '编辑腾空斜劈', exact: true }).click();
  const saved = page.locator('dialog.creative-card-dialog');
  await expect(saved.getByRole('textbox', { name: '构图说明', exact: true })).toHaveValue('低机位仰拍；近处架剑，远处腾空斜劈；简化人形');
  await expect(saved.getByRole('img', { name: '腾空斜劈的采用图', exact: true })).toBeVisible();
  // Closing a changed description must offer draft preservation.
  await saved.getByRole('textbox', { name: '构图说明', exact: true }).fill('尚未保存的动作说明');
  await saved.getByRole('button', { name: '关闭', exact: true }).click();
  await page.getByRole('button', { name: '继续编辑', exact: true }).click();
  await expect(saved.getByRole('textbox', { name: '构图说明', exact: true })).toHaveValue('尚未保存的动作说明');
  await saved.getByRole('button', { name: '关闭', exact: true }).click();
  await page.getByRole('button', { name: '舍弃修改', exact: true }).click();
  await page.getByRole('textbox', { name: '搜索分镜', exact: true }).fill('低机位');
  await expect(page.getByRole('button', { name: '编辑腾空斜劈', exact: true })).toBeVisible();
  await page.getByRole('textbox', { name: '搜索分镜', exact: true }).fill('不存在');
  await expect(page.getByText('没有匹配的分镜', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: '清空搜索', exact: true }).click();
  for (const theme of ['浅色', '深色']) {
    await page.getByRole('button', { name: theme, exact: true }).click();
    for (const width of [1440, 390]) {
      await page.setViewportSize({ width, height: 900 });
      await expect(page.getByRole('button', { name: '分镜库', exact: true })).toBeVisible();
      await expect(page.getByRole('button', { name: '新建分镜', exact: true })).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
      await info.attach(`${theme}-${width}`, { body: await page.screenshot({ fullPage: true }), contentType: 'image/png' });
    }
  }
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.getByRole('button', { name: '归档腾空斜劈', exact: true }).click();
  await expect(page.getByRole('button', { name: '编辑腾空斜劈', exact: true })).toHaveCount(0);
  await page.getByRole('combobox', { name: '卡片归档状态', exact: true }).click();
  await page.getByRole('option', { name: '已归档', exact: true }).click();
  await expect(page.getByRole('button', { name: '编辑腾空斜劈', exact: true })).toBeVisible();
  expect(errors).toEqual([]);
});
