import {createRequire} from 'node:module';
import {fileURLToPath} from 'node:url';
import {resolve} from 'node:path';
import {mkdir, writeFile} from 'node:fs/promises';
const root = fileURLToPath(new URL('../', import.meta.url));
const require = createRequire(resolve(root, 'web/package.json'));
const {_electron} = require('@playwright/test');
const packaged = process.env.FPL_DESKTOP_APP;
const output = resolve(root, process.env.FPL_DESKTOP_TEST_OUTPUT || '.local/desktop-smoke');
await mkdir(output, {recursive:true});
const electron = await _electron.launch({
 executablePath: packaged ? resolve(packaged,'Contents/MacOS/Electron') : createRequire(resolve(root, 'desktop/package.json'))('electron'),
 timeout: 30000,
 args: packaged ? [] : [resolve(root,'desktop')],
 env: {...process.env, PYTHONPATH: '', FPL_DESKTOP_STATE_ROOT: resolve(output,'state')},
});
const electronProcess = electron.process();
try {
 const window = await electron.firstWindow({timeout:60000});
 await window.waitForURL('**/core/');
 await window.getByRole('heading', {name:'视觉创作工坊',exact:true}).waitFor();
 await window.screenshot({path:resolve(output,'core-home.png')});
 await window.locator('.home-resource-link', {hasText:'视觉创作工坊'}).click();
 await window.waitForURL('**/apps/visual-workshop');
 await window.waitForLoadState('networkidle');
 const errors = [];
 window.on('pageerror', error => errors.push(error.message));
 const body = await window.locator('body').innerText();
 if (/使用 Core 账号登录|登录已失效/.test(body)) throw new Error('Desktop bootstrap did not authenticate');
 await window.screenshot({path:resolve(output,'visual.png')});
 const result = await window.evaluate(async () => {
  const identity = await fetch('/v1/auth/me').then(r=>r.json());
  const core = await fetch('/v1/core/identity/me').then(r=>r.json());
  return {identity,core};
 });
 if (!result.identity.user || !result.core.account) throw new Error('Missing authenticated identities');
 const projects = await window.evaluate(async endpoint => {
  const response = await fetch(endpoint);
  return {status: response.status, detail: await response.text()};
 }, '/v1/visual-workshop/projects');
 if (projects.status !== 200) throw new Error('Product project list failed: ' + projects.detail);

 await window.goto(new URL('/core/model-service',window.url()).href);
 await window.waitForLoadState('networkidle');
 await window.getByRole('heading',{name:'模型与智能体',exact:true}).waitFor({timeout:15000});
 await window.screenshot({path:resolve(output,'models.png')});
 await window.goto(new URL('/core/integrations',window.url()).href);
 await window.getByRole('heading',{name:'集成中心',exact:true}).waitFor();
 await window.locator('.brand-mark').evaluate(image => {
  if (!image.complete || image.naturalWidth === 0) throw new Error('Core brand asset did not load');
 });
 await window.screenshot({path:resolve(output,'integrations.png')});
 await window.getByRole('button',{name:'深色',exact:true}).click();
 await window.screenshot({path:resolve(output,'integrations-dark.png')});
 await window.setViewportSize({width:860,height:760});
 await window.screenshot({path:resolve(output,'integrations-narrow.png')});
 await window.setViewportSize({width:1440,height:960});
 await window.getByRole('button',{name:'项目',exact:true}).click();
 await window.waitForURL('**/apps/visual-workshop');
 await window.waitForLoadState('networkidle');
 if (await window.getByText('项目中心', {exact:true}).count()) throw new Error('Project navigation opened the old application center');
 await window.locator('.workshop-brand img').evaluate(image => {
  if (!image.complete || image.naturalWidth === 0) throw new Error('Product brand asset did not load');
 });
 await window.screenshot({path:resolve(output,'projects.png')});
 await window.getByRole('button',{name:'返回首页',exact:true}).click();
 await window.waitForURL('**/core/');
 await window.getByRole('heading',{name:'视觉创作工坊',exact:true}).waitFor();

 await writeFile(resolve(output,'result.json'),JSON.stringify({passed:errors.length===0,errors,mappedAccountIdsPresent:Boolean(result.identity.user.id && result.core.account.id)},null,2));
 if(errors.length) throw new Error(errors.join('\n'));
} finally {
 await Promise.race([electron.close(), new Promise(resolve => setTimeout(resolve, 5000))]);
 if (electronProcess.exitCode === null) electronProcess.kill('SIGKILL');
} 
