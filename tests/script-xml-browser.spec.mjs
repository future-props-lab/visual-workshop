import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { spawn } from 'node:child_process';
import { randomUUID } from 'node:crypto';
const require = createRequire(new URL('../web/package.json', import.meta.url));
const { test, expect } = require('@playwright/test');
const product = fileURLToPath(new URL('../', import.meta.url));
let base;
let server;
let serverLog = '';

test.beforeAll(async () => {
  server = spawn(product + '.runtime/venv/bin/python', ['-c', `
from tempfile import TemporaryDirectory
from pathlib import Path
import socket, uvicorn
from fpl_visual.embedded import prepare
from fpl_visual.gateway import create_app
with TemporaryDirectory(prefix='fpl-xml-proof-') as directory:
    listener = socket.socket()
    listener.bind(('127.0.0.1', 0))
    port = listener.getsockname()[1]
    root = Path(directory) / 'app'
    host = prepare(root, port)
    app = create_app(root, port=port, run_worker=False, embedded_core=host, launch_secret='isolated-xml-proof')
    print(f'PROOF_BASE=http://127.0.0.1:{port}', flush=True)
    uvicorn.Server(uvicorn.Config(app, log_level='error')).run(sockets=[listener])
`], { env: { ...process.env, PYTHONPATH: product + 'python:' + product + '.runtime/core-source/maintenance/reference-python' }, stdio: ['ignore', 'pipe', 'pipe'] });
  server.stdout.on('data', chunk => { serverLog += chunk; });
  server.stderr.on('data', chunk => { serverLog += chunk; });
  await expect.poll(async () => {
    if (server.exitCode !== null) throw new Error(serverLog);
    base = serverLog.match(/PROOF_BASE=(http:\/\/127\.0\.0\.1:\d+)/)?.[1];
    if (!base) return false;
    try { return (await fetch(base + '/health')).ok; } catch { return false; }
  }, { timeout: 20000 }).toBe(true);
});
test.afterAll(async () => {
  if (server && server.exitCode === null) {
    const exited = new Promise(resolve => server.once('exit', resolve));
    server.kill('SIGTERM');
    await exited;
  }
});

test('real clipboard XML edits preserve content and identities through save and reload', async ({ page, context }, info) => {
  info.annotations.push({ type: 'twp', description: 'script-xml.clipboard' });
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: base });
  const session = await context.request.post(base + '/__desktop/session', { headers: { Origin: base, 'x-fpl-launch': 'isolated-xml-proof' } });
  expect(session.ok()).toBe(true);
  const csrf = (await context.cookies()).find(cookie => cookie.name === 'dsh_visual_workshop_csrf').value;
  const headers = { Origin: base, 'X-CSRF-Token': csrf };
  const projectResponse = await context.request.post(base + '/v1/visual-workshop/projects', { headers, data: { title: 'XML 剪贴板往返验收', kind: 'canvas' } });
  expect(projectResponse.ok()).toBe(true);
  const project = await projectResponse.json();
  const scriptUrl = base + `/v1/visual-workshop/projects/${project.id}/script`;
  const initial = await (await context.request.get(scriptUrl)).json();
  const original = [
    { id: randomUUID(), kind: 'narrative', text: '雨水沿玻璃滑落。', separator: '\r\n', speaker_name: '', speaker_card_id: null },
    { id: randomUUID(), kind: 'dialogue', text: '  林舟:  再等一会儿。', separator: '\n', speaker_name: '林舟', speaker_card_id: null },
    { id: randomUUID(), kind: 'sound', text: '持续细雨声。', separator: '', speaker_name: '', speaker_card_id: null },
  ];
  const shot = { id: randomUUID(), title: '全景建立', heading: '室内 · 咖啡馆 · 夜', blocks: original };
  const seed = await context.request.put(scriptUrl, { headers, data: {
    expected_revision: initial.revision,
    episodes: [{ id: randomUUID(), title: '第1集：雨停之前', scenes: [{ id: randomUUID(), title: '场景1：咖啡馆', shots: [shot] }] }],
  } });
  expect(seed.ok(), await seed.text()).toBe(true);
  const source = page.getByRole('textbox', { name: '当前镜头 XML 源码' });
  const visibleBlocks = page.locator('.script-block-list textarea[data-block-id]');
  async function screenshot(name) {
    await info.attach(name, { body: await page.screenshot({ fullPage: true }), contentType: 'image/png' });
  }
  async function file(name, content) {
    await info.attach(name, { body: Buffer.from(typeof content === 'string' ? content : JSON.stringify(content, null, 2)), contentType: 'text/plain' });
  }
  async function openShot() {
    await page.locator('.visual-project-header').getByRole('tab', { name: '剧本', exact: true }).click();
    await page.getByRole('textbox', { name: '搜索集、场景与镜头' }).fill('全景建立');
    await page.getByRole('button', { name: '全景建立', exact: true }).click();
  }
  async function copyXml() {
    await page.getByRole('tab', { name: 'XML 源码' }).click();
    await page.getByRole('button', { name: '复制 XML', exact: true }).click();
    await expect(page.getByRole('status').filter({ hasText: '已复制 XML' })).toBeVisible();
    const copied = await page.evaluate(() => navigator.clipboard.readText());
    expect(copied).toBe(await source.inputValue());
    expect(copied).not.toMatch(/\b(?:separator|prefix|speaker_card_id)=|[0-9a-f]{8}-[0-9a-f-]{27}/);
    return copied;
  }
  async function pasteXml(xml) {
    await page.evaluate(value => navigator.clipboard.writeText(value), xml);
    await source.click();
    await page.keyboard.press('ControlOrMeta+A');
    await page.keyboard.press('ControlOrMeta+V');
    await expect(source).toHaveValue(xml);
    await expect(page.locator('.script-xml-error')).toHaveCount(0);
  }
  async function values() { return visibleBlocks.evaluateAll(nodes => nodes.map(node => ({ id: node.dataset.blockId, text: node.value }))); }
  async function saveAndRead() {
    const response = page.waitForResponse(response => response.url() === scriptUrl && response.request().method() === 'PUT');
    await page.getByRole('button', { name: '保存剧本', exact: true }).click();
    expect((await response).ok()).toBe(true);
    const saved = await (await context.request.get(scriptUrl)).json();
    return saved.episodes[0].scenes[0].shots[0];
  }
  await test.step('复制精简 XML，修改对白并用真实粘贴快捷键回写', async () => {
    await page.goto(base + `/apps/visual-workshop/projects/${project.id}/canvas`);
    await openShot();
    const xml = await copyXml();
    await file('01-copied.xml', xml);
    await pasteXml(xml.replace('再等一会儿。', '雨停后就走。'));
    await page.getByRole('tab', { name: '可视化', exact: true }).click();
    await expect(page.getByRole('textbox', { name: 'Block 2 内容', exact: true })).toHaveValue('雨停后就走。');
    await expect(page.getByRole('textbox', { name: 'Block 2 角色名', exact: true })).toHaveValue('林舟');
    await screenshot('01-edited-dialogue');
  });
  let newId;
  let combined;
  await test.step('再次复制，删除对白、新增音乐、重排并检查身份与可视化同步', async () => {
    const xml = await copyXml();
    const lines = xml.split('\n');
    combined = ['<shot>', lines.find(line => line.includes('id="b3"')).replace('持续细雨声。', '雨声渐弱。'), '  <music>轻柔钢琴声。</music>', lines.find(line => line.includes('id="b1"')).replace('雨水沿玻璃滑落。', '窗外的雨渐渐停了。'), '</shot>'].join('\n');
    await pasteXml(combined);
    await screenshot('02-pasted-compact-xml');
    await page.getByRole('tab', { name: '可视化', exact: true }).click();
    await expect(visibleBlocks).toHaveCount(3);
    const actual = await values();
    await file('02-visual-blocks.json', actual);
    await screenshot('02-added-deleted-reordered');
    expect(actual.map(block => block.text)).toEqual(['雨声渐弱。', '轻柔钢琴声。', '窗外的雨渐渐停了。']);
    expect(actual[0].id).toBe(original[2].id);
    expect(actual[2].id).toBe(original[0].id);
    newId = actual[1].id;
    expect(original.map(block => block.id)).not.toContain(newId);
    await expect(page.getByRole('textbox', { name: /角色名/ })).toHaveCount(0);
  });
  await test.step('未保存时继续粘贴修改，保存后通过真实 API 核对并刷新重开', async () => {
    await copyXml();
    await pasteXml(combined.replace('轻柔钢琴声。', '钢琴声渐弱。'));
    await page.getByRole('tab', { name: '可视化', exact: true }).click();
    expect((await values())[1].id).toBe(newId);
    const saved = await saveAndRead();
    await file('03-saved-shot.json', saved);
    expect(saved.blocks.map(block => block.id)).toEqual([original[2].id, newId, original[0].id]);
    expect(saved.blocks.map(block => block.kind)).toEqual(['sound', 'music', 'narrative']);
    expect(saved.blocks[1].speaker_name).toBe('');
    expect(saved.blocks[1].speaker_card_id).toBeNull();
    expect(saved.text).toBe('雨声渐弱。\n\n钢琴声渐弱。\n\n窗外的雨渐渐停了。\r\n');
    await page.reload();
    await openShot();
    expect((await values()).map(block => block.id)).toEqual(saved.blocks.map(block => block.id));
    expect((await values()).map(block => block.text)).toEqual(saved.blocks.map(block => block.text));
    await screenshot('03-reloaded-visual');
  });
  await test.step('保存后再次复制并重排新增段落，确认短编号映射和持久化', async () => {
    const xml = await copyXml();
    const lines = xml.split('\n');
    const reordered = ['<shot>', lines.find(line => line.includes('id="b2"')), lines.find(line => line.includes('id="b3"')), lines.find(line => line.includes('id="b1"')), '</shot>'].join('\n');
    await pasteXml(reordered);
    const saved = await saveAndRead();
    expect(saved.blocks.map(block => block.id)).toEqual([newId, original[0].id, original[2].id]);
    await file('04-reordered-saved.json', saved);
    await page.reload();
    await openShot();
    expect((await values()).map(block => block.id)).toEqual(saved.blocks.map(block => block.id));
    await screenshot('04-final-visual');
    await copyXml();
    await screenshot('04-final-xml');
  });
  expect(errors).toEqual([]);
});
