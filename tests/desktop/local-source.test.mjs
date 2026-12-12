import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { copyFile, mkdir, mkdtemp, readFile, rm, symlink, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
import { setTimeout as delay } from 'node:timers/promises';

const receipt = {
  schema_version: 1, service:'dsh-visual-workshop', runtime:'go', instance:'owned',
  origin:'http://127.0.0.1:34219', boot_id:'one', running:true, ready:true,
};

async function fixture(t) {
  const dir = await mkdtemp(join(tmpdir(), 'visual-source-'));
  t.after(() => rm(dir,{recursive:true,force:true}));
  const file = name => join(dir,name);
  await mkdir(file('scripts'));
  await mkdir(file('.runtime'));
  await symlink(new URL('../../.runtime/core-source',import.meta.url),file('.runtime/core-source'),'dir');
  await copyFile(new URL('../../scripts/local-source.mjs',import.meta.url),file('scripts/local-source.mjs'));
  const shell = 'desktop/node_modules/@fpl/desktop-runtime';
  await mkdir(file(shell),{recursive:true});
  await writeFile(file(shell+'/package.json'), JSON.stringify({exports:{'./development-app':'./fake.mjs'}}));
  await writeFile(file(shell+'/fake.mjs'), 'export const developmentDesktopExecutable = () => process.env.SHELL_PATH');
  await writeFile(file('desktop/local-source.mjs'), `import {appendFileSync} from 'node:fs';
    appendFileSync('opened',process.env.FPL_VISUAL_LOCAL_URL+'\\n');`);
  await writeFile(file('opened'),'');
  await writeFile(file('go-owner.json'),JSON.stringify({application_id:receipt.service,instance:'owned',runtime:'go',embedded_core:true}));
  await writeFile(file('config'),JSON.stringify({
    version:2,visual_binary:file('cli'),visual_root:dir,visual_port:34219,web_root:dir,
    media_python:file('python'),media_script:file('media'),media_tools:file('tools'),
  }),{mode:0o600});
  await writeFile(file('cli'),`#!/usr/bin/env node
    const fs=require('node:fs'), action=process.argv[2];
    if (action==='start' && (!process.argv.includes('--desktop-entry') ||
      process.env.FPL_MEDIA_ENGINE_SCRIPT!==process.argv[4]+'/media')) process.exit(3);
    const queue=JSON.parse(fs.readFileSync('queue'));
    fs.appendFileSync('calls',action+'\\n');
    const next=queue.shift();
    fs.writeFileSync('queue',JSON.stringify(queue));
    if (typeof next==='string') {console.error(next);process.exit(1)}
    console.log(JSON.stringify(next));
  `,{mode:0o700});
  return {
    missing:file('missing'),
    opened:() => readFile(file('opened'),'utf8'),
    async run(action, queue, executable = process.execPath) {
      await writeFile(file('calls'),'');
      await writeFile(file('queue'),JSON.stringify(queue));
      const result=spawnSync(process.execPath,['scripts/local-source.mjs',action,'--runtime',file('config')],{
        cwd:dir,timeout:10000,encoding:'utf8',env:{PATH:process.env.PATH,SHELL_PATH:executable},
      });
      assert.ifError(result.error);
      return {...result,calls:(await readFile(file('calls'),'utf8')).trim().split('\n')};
    },
  };
}

test('refuse an existing instance on another port, leaving status and stop available', async t => {
  const {run,opened}=await fixture(t);
  const old={...receipt,origin:'http://127.0.0.1:34218'};
  const result=await run('open',[old]);
  assert.notEqual(result.status,0);
  assert.match(result.stderr,/端口/);
  assert.equal(result.stdout,'');
  assert.deepEqual(result.calls,['start']);
  assert.equal(await opened(),'');
  for(const action of ['status','stop','resume']){
    const control=await run(action,[old]);
    assert.equal(control.status,0,control.stderr);
    assert.equal(JSON.parse(control.stdout).visual.origin,old.origin);
    assert.deepEqual(control.calls,[action]);
  }
});

test('an unconfirmed start only polls, then opens the same confirmed instance once', async t => {
  const {run,opened}=await fixture(t);
  const idle={...receipt,running:false,ready:false,boot_id:'',origin:''};
  const result=await run('open',['启动结果未确认',idle,receipt,receipt]);
  assert.equal(result.status,0,result.stderr);
  assert.deepEqual(result.calls,['start','status','status','status']);
  const url=receipt.origin+'/__desktop/entry';
  assert.deepEqual(JSON.parse(result.stdout),{ready:true,url});
  for(let i=0;i<100&&!await opened();i++) await delay(20);
  assert.equal(await opened(),url+'\n');
});

test('a replaced instance, a rejected start or a failed spawn must not print success', async t => {
  const {run,opened,missing}=await fixture(t);
  const replaced=await run('start',[{...receipt,ready:false},{...receipt,boot_id:'two'}]);
  assert.deepEqual(replaced.calls,['start','status']);
  assert.match(replaced.stderr,/实例/);
  const cancelled=await run('open',['用户取消']);
  assert.deepEqual(cancelled.calls,['start']);
  const failed=await run('open',[receipt,receipt],missing);
  for(const result of [replaced,cancelled,failed]){
    assert.notEqual(result.status,0);
    assert.equal(result.stdout,'');
  }
  assert.equal(await opened(),'');
});
