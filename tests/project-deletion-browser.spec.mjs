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
with TemporaryDirectory(prefix='fpl-deletion-proof-') as directory:
    listener = socket.socket()
    listener.bind(('127.0.0.1', 0))
    port = listener.getsockname()[1]
    root = Path(directory) / 'app'
    host = prepare(root, port)
    app = create_app(root, port=port, run_worker=False, embedded_core=host, launch_secret='isolated-deletion-proof')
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

test('chooses retained cards and a successor then verifies original bytes after deletion', async ({ page, context }, info) => {
  info.annotations.push({ type: 'twp', description: 'project-deletion.browser' });
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  const session = await context.request.post(base + '/__desktop/session', { headers: { Origin: base, 'x-fpl-launch': 'isolated-deletion-proof' } });
  expect(session.ok()).toBe(true);
  const csrf = (await context.cookies()).find(cookie => cookie.name === 'dsh_visual_workshop_csrf').value;
  const headers = { Origin: base, 'X-CSRF-Token': csrf };
  const prefix = base + '/v1/visual-workshop';
  async function post(url, data) {
    const response = await context.request.post(url, { headers, data });
    expect(response.ok(), await response.text()).toBe(true); return response.json();
  }
  const project = await post(prefix + '/projects', { title: '删除预览 · 关联原件与主卡接任', kind: 'canvas' });
  const peer = await post(prefix + '/projects', { title: '仍在使用共享角色的项目', kind: 'canvas' });
  const image = execFileSync(product + '.runtime/venv/bin/python', ['-c', 'from PIL import Image; import sys; Image.new("RGB", (160, 100), "#d68c61").save(sys.stdout.buffer, format="PNG")']);
  async function upload(projectId) {
    const response = await context.request.post(base + '/v1/files', { headers,
      multipart: { ...(projectId ? { project_id: projectId } : {}), upload: { name: '角色原件.png', mimeType: 'image/png', buffer: image } } });
    expect(response.ok(), await response.text()).toBe(true); return response.json();
  }
  const original = await upload(project.id), library = await upload();
  const main = await post(prefix + '/asset-cards', { kind: 'character', title: '林舟 · 原主卡', adopted_asset_id: original.id });
  const successor = await post(prefix + '/asset-cards', { kind: 'character', title: '林舟 · 日常服', adopted_asset_id: library.id, parent_id: main.id, parent_asset_id: original.id });
  const sibling = await post(prefix + '/asset-cards', { kind: 'character', title: '林舟 · 雨衣', adopted_asset_id: library.id, parent_id: main.id, parent_asset_id: original.id });
  const shared = await post(prefix + '/asset-cards', { kind: 'character', title: '跨项目共享角色', adopted_asset_id: original.id });
  const definition = await post(prefix + `/projects/${peer.id}/settings`, { kind: 'character', title: '共享角色' });
  const association = await (await context.request.get(prefix + `/projects/${peer.id}/settings/${definition.id}/impact?card_id=${shared.id}`)).json();
  await post(prefix + `/projects/${peer.id}/settings/${definition.id}/association`, {
    action: 'link', direction: 'card_to_setting', expected_revision: definition.revision, card_id: shared.id, confirmation: association.confirmation,
  });
  const dialog = page.getByRole('dialog');
  const cards = dialog.locator('.project-deletion-card');
  await test.step('打开真实删除预览，查看原件与被其他项目引用的保护提示', async () => {
    await page.goto(base + '/apps/visual-workshop/projects');
    const projectCard = page.locator('.workshop-project-card').filter({ hasText: project.title });
    // The title and delete action share the same project card container.
    await projectCard.getByRole('button', { name: '删除', exact: true }).click();
    await expect(dialog.getByText('关联设定卡（4）', { exact: true })).toBeVisible();
    await expect(cards.getByRole('checkbox', { checked: true })).toHaveCount(4);
    await expect(cards.filter({ hasText: shared.title }).getByRole('checkbox')).toBeDisabled();
    await expect(dialog.getByText('必须保留：被“仍在使用共享角色的项目”使用')).toBeVisible();
    await expect.poll(async () => dialog.locator('img').evaluateAll(images => images.every(image => image.complete && image.naturalWidth > 0))).toBe(true);
  });
  await test.step('明暗主题与窄屏检查，确认列表滚动且操作始终可见', async () => {
    for (const theme of ['浅色', '深色']) {
      await dialog.getByRole('button', { name: '取消', exact: true }).click();
      await page.getByRole('button', { name: theme, exact: true }).click();
      await page.locator('.workshop-project-card').filter({ hasText: project.title }).getByRole('button', { name: '删除', exact: true }).click();
      await expect(dialog.getByText('关联设定卡（4）', { exact: true })).toBeVisible();
      await info.attach(`${theme}-wide`, { body: await page.screenshot(), contentType: 'image/png' });
      await page.setViewportSize({ width: 390, height: 844 });
      await expect(dialog.getByRole('button', { name: '确认删除', exact: true })).toBeInViewport();
      expect(await dialog.evaluate(element => element.scrollWidth <= element.clientWidth)).toBe(true);
      expect(await dialog.locator('h2').evaluate(element => {
        const bounds = element.getBoundingClientRect();
        return Boolean(document.elementFromPoint(bounds.x + bounds.width / 2, bounds.y + bounds.height / 2)?.closest('[role="dialog"]'));
      })).toBe(true);
      await info.attach(`${theme}-narrow`, { body: await page.screenshot(), contentType: 'image/png' });
      await page.setViewportSize({ width: 1440, height: 1000 });
    }
  });
  await test.step('删除原主卡并手选新主卡，保留其他变体和共享卡', async () => {
    await cards.filter({ has: page.getByText(main.title, { exact: true }) }).getByRole('checkbox').uncheck();
    await expect(dialog.getByRole('button', { name: '确认删除', exact: true })).toBeDisabled();
    await dialog.getByRole('combobox', { name: `为“${main.title}”选择新主卡` }).selectOption(successor.id);
    await expect(dialog.getByRole('button', { name: '确认删除', exact: true })).toBeEnabled();
    await dialog.locator('.project-deletion-body').evaluate(element => element.scrollTop = element.scrollHeight);
    await info.attach('successor-selection', { body: await page.screenshot(), contentType: 'image/png' });
    await dialog.getByRole('button', { name: '确认删除', exact: true }).click();
    await expect(dialog).toHaveCount(0);
  });
  await test.step('通过真实 API 核对卡片接任与保留原件的字节内容', async () => {
    expect((await context.request.get(prefix + `/projects/${project.id}`)).status()).toBe(404);
    expect((await context.request.get(prefix + `/asset-cards/${main.id}`)).status()).toBe(404);
    const newMain = await (await context.request.get(prefix + `/asset-cards/${successor.id}`)).json();
    const child = await (await context.request.get(prefix + `/asset-cards/${sibling.id}`)).json();
    const kept = await (await context.request.get(prefix + `/asset-cards/${shared.id}`)).json();
    expect(newMain.parent_id).toBeNull(); expect(child.parent_id).toBe(successor.id);
    expect(kept.media_projects[original.id]).toBeNull();
    expect(await (await context.request.get(base + `/v1/files/${original.id}/content`)).body()).toEqual(image);
    expect(await (await context.request.get(base + `/v1/files/${library.id}/content`)).body()).toEqual(image);
    await page.reload();
    await expect(page.getByRole('heading', { name: project.title, exact: true })).toHaveCount(0);
    await info.attach('persisted-deletion.json', { body: Buffer.from(JSON.stringify({ newMain, child, kept }, null, 2)), contentType: 'application/json' });
    expect(errors).toEqual([]);
  });
});
