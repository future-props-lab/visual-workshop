/** Normal App and Source use the same owned embedded application and Library data. */
import {execFile} from 'node:child_process';import {promisify} from 'node:util';import {readFile,lstat} from 'node:fs/promises';import {resolve,isAbsolute} from 'node:path';import {fileURLToPath} from 'node:url';
const repo=fileURLToPath(new URL('../',import.meta.url)),runtime=process.env.FPL_VISUAL_SOURCE_RUNTIME||resolve(repo,'.runtime/local-source.json');
const st=await lstat(runtime);if(!st.isFile()||st.isSymbolicLink()||(st.mode&0o077))throw Error('需要本应用的私有运行配置；未创建替代空库');
const q=JSON.parse(await readFile(runtime,'utf8'));if(q.version!==2||!isAbsolute(q.visual_root))throw Error('当前账号尚未完成内嵌迁入；未启动旧服务');
const {stdout}=await promisify(execFile)(process.execPath,[resolve(repo,'scripts/local-source.mjs'),'start','--runtime',runtime],{cwd:repo,env:{...process.env,ELECTRON_RUN_AS_NODE:'1'},timeout:240000,maxBuffer:1<<20});const started=JSON.parse(stdout);if(!started.ready)throw Error('视觉工坊尚未就绪');
process.env.FPL_VISUAL_LOCAL_URL=started.url;process.env.FPL_VISUAL_LOCAL_STATE=resolve(q.visual_root,'desktop');process.env.FPL_VISUAL_SOURCE_RUNTIME=runtime;process.env.FPL_VISUAL_NORMAL_APP='1';await import('./local-source.mjs');
