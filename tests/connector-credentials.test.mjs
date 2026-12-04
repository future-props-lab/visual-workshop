import test from 'node:test';
import assert from 'node:assert/strict';
import {mkdtemp,writeFile,rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {WorkshopClient} from '../lib/visual/client.js';
test('enhanced tools use the current provider-owned credential location and observe rotation',async t=>{
 const root=await mkdtemp(join(tmpdir(),'fpl-visual-credentials-'));t.after(()=>rm(root,{recursive:true,force:true}));
 const first=join(root,'first.json'),second=join(root,'second.json'),endpoint='http://127.0.0.1:9360';
 await writeFile(first,JSON.stringify({endpoint,token:'synthetic-first'}),{mode:0o600});await writeFile(second,JSON.stringify({endpoint,token:'synthetic-second'}),{mode:0o600});
 let location=first;const client=new WorkshopClient({endpoint,credentialFileProvider:async()=>location});
 assert.equal((await client.credentials()).token,'synthetic-first');location=second;assert.equal((await client.credentials()).token,'synthetic-second');
 location=undefined;await assert.rejects(client.credentials(),/尚未提供已确认的凭据位置/);
 const explicit=new WorkshopClient({endpoint,credentialFile:first,credentialFileProvider:async()=>assert.fail('explicit override ignored')});assert.equal((await explicit.credentials()).token,'synthetic-first');
});
