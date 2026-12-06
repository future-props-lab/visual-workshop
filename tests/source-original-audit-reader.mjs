import {createHash} from 'node:crypto';import assert from 'node:assert/strict';
export async function readOriginalAsset(asset,{origin,cookie,originals,decoder,reconnections},attempt=0){
 const record={id:asset.id};
 try{
  const response=await fetch(origin+'/v1/files/'+asset.id+'/content',{headers:{Cookie:cookie},redirect:'error',signal:AbortSignal.timeout(180000)});record.status=response.status;record.mime=response.headers.get('content-type');record.kind=response.headers.get('x-fpl-file-kind');
  if(!response.ok){const problem=await response.json();throw Error(`content ${response.status}: ${problem.code||problem.title}`)}
  let bytes=0;const digest=createHash('sha256');for await(const chunk of response.body){digest.update(chunk);bytes+=chunk.length}record.bytes=bytes;record.sha256=digest.digest('hex');
  const original=originals.get(asset.id);if(original)assert.equal(record.sha256,original.sha256,'Original full SHA differs');if(typeof asset.bytes==='number')assert.equal(bytes,asset.bytes,'Original length differs');
  if(['image','video'].includes(record.kind)||/^(image|video)\//.test(record.mime)){
   const preview=await fetch(origin+'/v1/files/'+asset.id+'/thumbnail?size=320',{headers:{Cookie:cookie},redirect:'error',signal:AbortSignal.timeout(180000)});if(!preview.ok){const p=await preview.json();throw Error(`thumbnail ${preview.status}: ${p.code||p.title}`)}
   const data=Buffer.from(await preview.arrayBuffer()),mime=preview.headers.get('content-type');record.preview=await decoder.evaluate(async({encoded,mime})=>{const source=Uint8Array.from(atob(encoded),c=>c.charCodeAt(0)),url=URL.createObjectURL(new Blob([source],{type:mime}));try{const image=new Image();image.src=url;await image.decode();if(!image.naturalWidth||!image.naturalHeight)throw Error('Empty preview');return{width:image.naturalWidth,height:image.naturalHeight}}finally{URL.revokeObjectURL(url)}},{encoded:data.toString('base64'),mime});
  }
  if(record.kind==='video'||record.mime.startsWith('video/')){
   const r=await fetch(origin+'/v1/files/'+asset.id+'/media-info',{headers:{Cookie:cookie},redirect:'error',signal:AbortSignal.timeout(60000)});if(!r.ok){const p=await r.json();throw Error(`video info ${r.status}: ${p.code||p.title}`)}
   const info=await r.json();assert.deepEqual(Object.keys(info).sort(),['alpha_channel','codec','container','pixel_format']);assert.ok(['present','absent','unknown'].includes(info.alpha_channel));assert.equal(typeof info.codec,'string');assert.equal(typeof info.container,'string');record.videoInfo=info;
  }
 }catch(error){
  const code=error.cause?.code||error.code;
  if(attempt<2&&['ECONNREFUSED','ECONNRESET','EPIPE','UND_ERR_SOCKET'].includes(code)){
   reconnections.push({id:asset.id,attempt:attempt+1,code,at:new Date().toISOString()});const until=Date.now()+60000;let ready=false;
   while(Date.now()<until){try{const r=await fetch(origin+'/ready',{signal:AbortSignal.timeout(2000)}),s=await r.json();if(r.ok&&s.application==='dsh-visual-workshop'&&s.ready===true){ready=true;break}}catch{}await new Promise(r=>setTimeout(r,1000))}
   if(ready)return readOriginalAsset(asset,{origin,cookie,originals,decoder,reconnections},attempt+1);
  }
  record.error=error.message+(code?' ('+code+')':'');
 }
 return record;
}
export function collectAssetReferences(value,out=new Set()){
 if(!value||typeof value!=='object')return out;if(Array.isArray(value)){for(const item of value)collectAssetReferences(item,out);return out}
 for(const[key,item]of Object.entries(value)){if(/(?:^|_)(asset|file|image|video|audio)s?(?:_|$)/.test(key)&&!/(?:card|task|project)_ids?$/.test(key)){for(const id of Array.isArray(item)?item:[item])if(typeof id==='string'&&/^[a-f0-9-]{36}$/.test(id))out.add(id)}collectAssetReferences(item,out)}return out;
}
