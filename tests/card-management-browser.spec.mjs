import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { spawn, execFileSync } from 'node:child_process';
const require = createRequire(new URL('../web/package.json', import.meta.url));
const { test, expect } = require('@playwright/test');
const product = fileURLToPath(new URL('../', import.meta.url));
let base, server, log = '', authCookies;

test.beforeAll(async () => {
  server = spawn(product + '.runtime/venv/bin/python', ['-c', `
from tempfile import TemporaryDirectory
from pathlib import Path
import socket, uvicorn
from fpl_visual.embedded import prepare
from fpl_visual.gateway import create_app
with TemporaryDirectory(prefix='fpl-card-cleanup-proof-') as directory:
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

test('manages archived cards with protected references, explicit succession and optional files', async ({ page, context }, info) => {
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  const session = await context.request.post(base + '/__desktop/session', { headers: { Origin: base, 'x-fpl-launch': 'isolated-deletion-proof' } });
  expect(session.ok()).toBe(true);
  authCookies = await context.cookies();
  const csrf = (await context.cookies()).find(cookie => cookie.name === 'dsh_visual_workshop_csrf').value;
  const headers = { Origin: base, 'X-CSRF-Token': csrf };
  const prefix = base + '/v1/visual-workshop';
  async function post(path, data) {
    const response = await context.request.post(prefix + path, { headers, data });
    expect(response.ok(), await response.text()).toBe(true); return response.json();
  }
  const image = execFileSync(product + '.runtime/venv/bin/python', ['-c', 'from PIL import Image; import sys; Image.new("RGB", (160, 120), "#d68c61").save(sys.stdout.buffer, format="PNG")']);
  async function upload() {
    const response = await context.request.post(base + '/v1/files', { headers, multipart: { upload: { name: '参考图.png', mimeType: 'image/png', buffer: image } } });
    expect(response.ok(), await response.text()).toBe(true); return response.json();
  }
  const original = await upload(), variantImage = await upload(), unused = await upload();
  const main = await post('/asset-cards', { kind: 'character', title: '旧主卡', adopted_asset_id: original.id });
  const successor = await post('/asset-cards', { kind: 'character', title: '日常服变体', parent_id: main.id, parent_asset_id: original.id, adopted_asset_id: variantImage.id });
  const blocked = await post('/asset-cards', { kind: 'character', title: '项目仍在使用的角色', adopted_asset_id: original.id });
  const disposable = await post('/asset-cards', { kind: 'character', title: '可清理角色', adopted_asset_id: unused.id });
  const project = await post('/projects', { title: '引用保护示例', kind: 'canvas' });
  const setting = await post(`/projects/${project.id}/settings`, { kind: 'character', title: '角色' });
  const impact = await (await context.request.get(prefix + `/projects/${project.id}/settings/${setting.id}/impact?card_id=${blocked.id}`)).json();
  await post(`/projects/${project.id}/settings/${setting.id}/association`, { action: 'link', direction: 'card_to_setting', expected_revision: setting.revision, card_id: blocked.id, confirmation: impact.confirmation });
  // Association can update revisions; archive using current persisted values.
  const all = await (await context.request.get(prefix + '/asset-cards')).json();
  await post('/asset-cards/archive', { expected_revisions: Object.fromEntries(all.filter(card => card.id !== successor.id).map(card => [card.id, card.revision])), archived: true });
  await page.goto(base + '/apps/visual-workshop/card-library');
  await expect(page.getByRole('button', { name: '编辑日常服变体', exact: true })).toBeVisible();
  async function filter(value) {
    await page.getByRole('combobox', { name: '卡片归档状态' }).click();
    await page.getByRole('option', { name: value, exact: true }).click();
  }
  await filter('已归档');
  await expect(page.getByRole('button', { name: '编辑日常服变体', exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: '编辑旧主卡', exact: true })).toBeVisible();
  await page.getByRole('button', { name: '批量管理', exact: true }).click();
  await page.getByRole('button', { name: '全选当前结果', exact: true }).click();
  await expect(page.getByText('已选 3 张卡片', { exact: true })).toBeVisible();
  await filter('全部'); await expect(page.getByText('已选 0 张卡片', { exact: true })).toBeVisible();
  await filter('已归档'); await page.getByRole('button', { name: '全选当前结果', exact: true }).click();
  await page.getByRole('button', { name: '彻底删除已归档卡', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: '彻底删除设定卡', exact: true });
  await expect(dialog.getByText('仍被项目使用，请先解除引用', { exact: true })).toBeVisible();
    await expect(dialog.getByText('已选 2 张卡片', { exact: true })).toBeVisible();
  await expect(dialog.locator('.card-cleanup-list article').filter({ hasText: blocked.title }).getByRole('checkbox')).toBeDisabled();
  await expect(dialog.getByRole('checkbox', { name: '同时删除未被使用的关联文件' })).not.toBeChecked();
  await expect(dialog.getByRole('button', { name: '确认彻底删除', exact: true })).toBeDisabled();
  for (const theme of ['浅色', '深色']) {
    await dialog.getByRole('button', { name: '取消', exact: true }).click();
    await page.getByRole('button', { name: theme, exact: true }).click();
    await page.getByRole('button', { name: '彻底删除已归档卡', exact: true }).click();
    await expect(dialog.getByText('仍被项目使用，请先解除引用', { exact: true })).toBeVisible();
    await expect(dialog.getByText('已选 2 张卡片', { exact: true })).toBeVisible();
    await info.attach(`${theme}-wide`, { body: await page.screenshot(), contentType: 'image/png' });
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(dialog.getByRole('button', { name: '确认彻底删除', exact: true })).toBeInViewport();
    expect(await dialog.evaluate(element => element.scrollWidth <= element.clientWidth)).toBe(true);
    await info.attach(`${theme}-narrow`, { body: await page.screenshot(), contentType: 'image/png' });
    await page.setViewportSize({ width: 1440, height: 1000 });
  }
  await dialog.getByRole('combobox', { name: '为旧主卡选择新主卡' }).click();
  await page.getByRole('option', { name: successor.title, exact: true }).click();
  await dialog.getByRole('checkbox', { name: '同时删除未被使用的关联文件' }).check();
  await dialog.getByRole('button', { name: '确认彻底删除', exact: true }).click();
  const report = page.getByRole('dialog', { name: '卡片清理结果', exact: true });
  await expect(report.getByText('已删除 2 张卡片。已调整 1 张保留卡的主卡关系。', { exact: true })).toBeVisible();
  await expect(report.getByText(/文件：已删除 1 份 · 已保留 1 份 · 待重试 0 份/)).toBeVisible();
  await info.attach('cleanup-result', { body: await page.screenshot(), contentType: 'image/png' });
  await report.getByRole('button', { name: '完成', exact: true }).click();
  expect((await context.request.get(prefix + '/asset-cards/' + main.id)).status()).toBe(404);
  expect((await (await context.request.get(prefix + '/asset-cards/' + successor.id)).json()).parent_id).toBe(null);
  expect((await context.request.get(base + '/v1/files/' + unused.id + '/content')).status()).toBe(404);
  expect((await context.request.get(base + '/v1/files/' + original.id + '/content')).ok()).toBe(true);
  expect(errors).toEqual([]);
});

test('force-cleans a referenced empty card while preserving project definitions', async ({ page, context }, info) => {
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  if (authCookies) await context.addCookies(authCookies);
  else {
    const session = await context.request.post(base + '/__desktop/session', { headers: { Origin: base, 'x-fpl-launch': 'isolated-deletion-proof' } });
    expect(session.ok(), await session.text()).toBe(true);
  }
  const csrf = (await context.cookies()).find(cookie => cookie.name === 'dsh_visual_workshop_csrf').value;
  const headers = { Origin: base, 'X-CSRF-Token': csrf };
  const prefix = base + '/v1/visual-workshop';
  async function post(path, data) {
    const response = await context.request.post(prefix + path, { headers, data });
    expect(response.ok(), await response.text()).toBe(true); return response.json();
  }
  const project = await post('/projects', { title: '强制清理引用示例', kind: 'canvas' });
  const card = await post('/asset-cards', { kind: 'character', title: '强制清理的新建人设卡' });
  const setting = await post(`/projects/${project.id}/settings`, { kind: 'character', title: '保留角色设定', design: '保留名称与描述' });
  const impact = await (await context.request.get(prefix + `/projects/${project.id}/settings/${setting.id}/impact?card_id=${card.id}`)).json();
  await post(`/projects/${project.id}/settings/${setting.id}/association`, { action: 'link', direction: 'setting_to_card', expected_revision: setting.revision, card_id: card.id, confirmation: impact.confirmation });
  const current = await (await context.request.get(prefix + '/asset-cards/' + card.id)).json();
  await post('/asset-cards/archive', { expected_revisions: { [card.id]: current.revision }, archived: true });
  await page.goto(base + '/apps/visual-workshop/card-library');
  await page.getByRole('combobox', { name: '卡片归档状态' }).click();
  await page.getByRole('option', { name: '已归档', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: '彻底删除设定卡', exact: true });
  for (const theme of ['浅色', '深色']) {
    await page.getByRole('button', { name: theme, exact: true }).click();
    await page.getByRole('button', { name: '彻底删除保留角色设定', exact: true }).click();
    const row = dialog.locator('.card-cleanup-list article').filter({ hasText: '保留角色设定' });
    await expect(row.getByRole('checkbox')).toBeDisabled();
    await expect(dialog.getByRole('checkbox', { name: '强制清理：自动解除项目引用' })).not.toBeChecked();
    await dialog.getByRole('checkbox', { name: '强制清理：自动解除项目引用' }).check();
    await expect(row.getByRole('checkbox')).toBeEnabled();
    await expect(row.getByRole('checkbox')).not.toBeChecked();
    await row.getByRole('checkbox').check();
    await expect(dialog.getByRole('button', { name: '解除引用并彻底删除', exact: true })).toBeEnabled();
    await info.attach(`force-${theme}-wide`, { body: await page.screenshot(), contentType: 'image/png' });
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await dialog.evaluate(element => element.scrollWidth <= element.clientWidth)).toBe(true);
    await expect(dialog.getByRole('button', { name: '解除引用并彻底删除', exact: true })).toBeInViewport();
    await info.attach(`force-${theme}-narrow`, { body: await page.screenshot(), contentType: 'image/png' });
    await page.setViewportSize({ width: 1440, height: 1000 });
    if (theme === '浅色') await dialog.getByRole('button', { name: '取消', exact: true }).click();
  }
  await dialog.getByRole('button', { name: '解除引用并彻底删除', exact: true }).click();
  const report = page.getByRole('dialog', { name: '卡片清理结果', exact: true });
  await expect(report.getByText('已删除 1 张卡片。', { exact: true })).toBeVisible();
  await expect(report.getByText('已解除 1 个项目中的卡片关联。', { exact: true })).toBeVisible();
  await info.attach('force-cleanup-result', { body: await page.screenshot(), contentType: 'image/png' });
  const canvas = await (await context.request.get(prefix + `/projects/${project.id}/canvas`)).json();
  expect(canvas.project_card_ids).not.toContain(card.id);
  const definitions = await (await context.request.get(prefix + `/projects/${project.id}/settings`)).json();
  expect(definitions.find(item => item.id === setting.id)).toMatchObject({ card_id: null, title: '保留角色设定', design: '保留名称与描述' });
  expect((await context.request.get(prefix + '/asset-cards/' + card.id)).status()).toBe(404);
  expect(errors).toEqual([]);
});
