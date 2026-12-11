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
with TemporaryDirectory(prefix='fpl-material-upload-proof-') as directory:
    listener = socket.socket()
    listener.bind(('127.0.0.1', 0))
    port = listener.getsockname()[1]
    root = Path(directory) / 'app'
    host = prepare(root, port)
    app = create_app(root, port=port, run_worker=False, embedded_core=host, launch_secret='isolated-upload-proof')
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

test('opens one upload dialog with destinations and all sources, preserves failed choices and removes the old drawer', async ({ page, context }, info) => {
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  const session = await context.request.post(base + '/__desktop/session', {
    headers: { Origin: base, 'x-fpl-launch': 'isolated-upload-proof' },
  });
  expect(session.ok()).toBe(true);
  const csrf = (await context.cookies()).find(cookie => cookie.name === 'dsh_visual_workshop_csrf').value;
  const headers = { Origin: base, 'X-CSRF-Token': csrf };
  const prefix = base + '/v1/visual-workshop';
  async function post(path, data) {
    const response = await context.request.post(prefix + path, { headers, data });
    expect(response.ok(), await response.text()).toBe(true);
    return response.json();
  }
  const project = await post('/projects', { title: '素材上传验收', kind: 'canvas' });
  const other = await post('/projects', { title: '素材来源项目', kind: 'canvas' });
  const canvasPath = `${prefix}/projects/${project.id}/canvas`;
  const initial = await (await context.request.get(canvasPath)).json();
  const configured = await context.request.put(canvasPath, { headers, data: {
    expected_revision: initial.revision, nodes: [], edges: [],
    categories: [{ id: 'references', name: '参考素材', groups: ['第一组'] }, { id: 'drafts', name: '草稿', groups: [] }],
  } });
  expect(configured.ok(), await configured.text()).toBe(true);
  const image = execFileSync(product + '.runtime/venv/bin/python', ['-c', 'from PIL import Image; import sys; Image.new("RGB", (160, 120), "#d68c61").save(sys.stdout.buffer, format="PNG")']);
  const library = await context.request.post(base + '/v1/files', { headers, multipart: {
    upload: { name: '公共参考图.png', mimeType: 'image/png', buffer: image },
  } });
  expect(library.ok(), await library.text()).toBe(true);
  const source = await context.request.post(`${prefix}/projects/${other.id}/node-uploads`, { headers, multipart: {
    file: { name: '其他项目参考图.png', mimeType: 'image/png', buffer: image },
    expected_revision: '0', x: '0', y: '0',
  } });
  expect(source.ok(), await source.text()).toBe(true);
  await page.goto(`${base}/apps/visual-workshop/projects/${project.id}/canvas`);
  const upload = page.getByRole('button', { name: '上传素材', exact: true });
  const dialog = page.getByRole('dialog', { name: '上传素材', exact: true });
  const filesTab = page.getByRole('tab', { name: '文件', exact: true });
  if (!await upload.isVisible()) await filesTab.click();
  await expect(upload).toBeVisible();
  await expect(page.getByRole('button', { name: '导入 / 管理素材', exact: true })).toHaveCount(0);
  await expect(page.locator('[aria-label="项目素材库"]')).toHaveCount(0);
  await upload.click();
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('tab', { name: '本地文件' })).toHaveAttribute('aria-selected', 'true');
  await expect(page.locator('.board-material-pane .board-material-upload')).toHaveCount(0);
  await expect(dialog.getByRole('button', { name: '上传到项目', exact: true })).toBeDisabled();
  await dialog.getByRole('combobox', { name: '上传分类' }).click();
  await dialog.getByRole('option', { name: '参考素材', exact: true }).click();
  await dialog.getByRole('combobox', { name: '上传分组' }).click();
  await dialog.getByRole('option', { name: '第一组', exact: true }).click();
  await dialog.locator('input[type=file]').setInputFiles([
    { name: '本地参考图.png', mimeType: 'image/png', buffer: image },
    { name: '待移除.png', mimeType: 'image/png', buffer: image },
  ]);
  await dialog.getByRole('button', { name: '移除 待移除.png', exact: true }).click();
  await expect(dialog.getByLabel('待上传文件')).toContainText('本地参考图.png');
  // Fail before reaching the server: retry must retain both file and destination.
  let release;
  const gate = new Promise(resolve => { release = resolve; });
  await page.route('**/node-uploads', async route => {
    await gate;
    await route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ detail: '模拟保存冲突，请重试' }) });
  }, { times: 1 });
  await dialog.getByRole('button', { name: '上传到项目', exact: true }).click();
  await expect(dialog.getByRole('button', { name: '关闭上传素材' })).toBeDisabled();
  await expect(dialog.getByRole('button', { name: '上传到项目', exact: true })).toBeDisabled();
  release();
  await expect(dialog.getByRole('alert')).toContainText('模拟保存冲突');
  await expect(dialog.getByLabel('待上传文件')).toContainText('本地参考图.png');
  await expect(dialog.getByRole('combobox', { name: '上传分组' })).toHaveText(/第一组/);
  await dialog.getByRole('button', { name: '上传到项目', exact: true }).click();
  await expect(dialog).toHaveCount(0);
  let saved = await (await context.request.get(canvasPath)).json();
  expect(saved.nodes).toHaveLength(1);
  expect(saved.nodes[0]).toMatchObject({ category_id: 'references', group: '第一组' });
  await expect(upload).toBeFocused();

  for (const [scope, filename] of [['本项目', '本地参考图.png'], ['其他项目', '其他项目参考图.png'], ['总文件', '公共参考图.png']]) {
    await upload.click();
    await dialog.getByRole('tab', { name: scope, exact: true }).click();
    await dialog.getByRole('option', { name: filename.replace(/\.[^.]+$/, ''), exact: true }).click();
    await dialog.getByRole('button', { name: '添加到看板', exact: true }).click();
    await expect(dialog).toHaveCount(0);
  }
  saved = await (await context.request.get(canvasPath)).json();
  expect(saved.nodes).toHaveLength(4);
  for (const theme of ['浅色', '深色']) {
    // The compact workspace theme button lives in the application header.
    const themeButton = page.getByRole('button', { name: theme, exact: true });
    if (await themeButton.isVisible()) await themeButton.click();
    else await page.evaluate(value => {
      document.documentElement.dataset.theme = value;
    }, theme === '浅色' ? 'light' : 'dark');
    await upload.click();
    await expect(dialog.getByRole('button', { name: '关闭上传素材' })).toBeInViewport();
    await page.screenshot({ path: info.outputPath(`${theme}-wide.png`) });
    await info.attach(`${theme}-wide`, { path: info.outputPath(`${theme}-wide.png`), contentType: 'image/png' });
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(dialog.getByRole('button', { name: '关闭上传素材' })).toBeInViewport();
    await expect(dialog.getByRole('button', { name: '取消', exact: true })).toBeInViewport();
    expect(await dialog.evaluate(element => element.scrollWidth <= element.clientWidth)).toBe(true);
    await dialog.getByRole('combobox', { name: '上传分类' }).click();
    await dialog.getByRole('option', { name: '草稿', exact: true }).click();
    await expect(dialog.getByRole('combobox', { name: '上传分组' })).toHaveText(/未分组/);
    await page.screenshot({ path: info.outputPath(`${theme}-narrow.png`) });
    await info.attach(`${theme}-narrow`, { path: info.outputPath(`${theme}-narrow.png`), contentType: 'image/png' });
    await dialog.getByRole('button', { name: '关闭上传素材' }).click();
    await expect(dialog).toHaveCount(0);
    await page.setViewportSize({ width: 1440, height: 1000 });
    if (!await upload.isVisible()) await filesTab.click();
  }
  await upload.click();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(upload).toBeFocused();
  await page.getByRole('button', { name: '收起素材面板' }).click();
  await expect(upload).toHaveCount(0);
  await filesTab.click();
  await expect(upload).toBeVisible();
  expect(errors).toEqual([]);
});

