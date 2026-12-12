// @vitest-environment jsdom
import {act} from 'react';
import {createRoot, type Root} from 'react-dom/client';
import {QueryClient,QueryClientProvider} from '@tanstack/react-query';
import {afterEach,expect,it,vi} from 'vitest';
import { GenerationIdentityContext } from "../src/features/visual-workshop/generation/generationIdentity";
import {DeclaredModelParameters} from '../src/features/visual-workshop/generation/DeclaredModelParameters';
import {useGenerationDrawerController} from '../src/features/visual-workshop/generation/useGenerationDrawerController';
const ports=vi.hoisted(()=>({options:vi.fn(),post:vi.fn()}));
vi.mock('../src/features/visual-workshop/api',async original=>({...await original<object>(),getGenerationOptions:ports.options,createGenerationTask:ports.post}));
Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});
let root:Root|undefined,host:HTMLDivElement,client:QueryClient,c:ReturnType<typeof useGenerationDrawerController>;
afterEach(()=>{if(root)act(()=>root!.unmount());root=undefined;client?.clear();host?.remove();sessionStorage.clear();vi.clearAllMocks()});
const models=[
 {id:'u06',provider_id:'p',kind:'video',workflow_capabilities:{reference_limits:{image:1,audio:3,video:0},supports_ratio:false,parameters:{width:{default:1344,minimum:256,maximum:2048,step:32},height:{default:768,minimum:256,maximum:2048,step:32},seed:{default:null,minimum:0,maximum:2**50,step:1}}}},
 {id:'u17',provider_id:'p',kind:'video',workflow_capabilities:{reference_limits:{image:9,audio:3,video:1},supports_ratio:true,parameters:{megapixels:{default:.9,minimum:.1,maximum:2,step:.1},upscale_factor:{default:1.5,minimum:1,maximum:2,step:.1}}}},
 {id:'raw',provider_id:'p',kind:'video',parameter_fields:{duration:{label:'时长',type:'number',minimum:1,maximum:15,default:5,step:1},resolution:{label:'分辨率',type:'string',choices:['768p竖','768p横'],default:'768p竖'},workflow_mode:{label:'生成模式',type:'string',choices:['高质模式','高速模式'],default:'高质模式'}},video_capabilities:{supports_duration:false,supported_modes:['reference','text'],reference_limits:{image:9,audio:0,video:0},resolutions:[],ratios:[]}},
];
let savedDraft: unknown;
async function mount(draft?:unknown, catalog = models){
 ports.options.mockResolvedValue({models:catalog});ports.post.mockResolvedValue({id:'new-task',project_id:'isolated'});
 function Harness(){c=useGenerationDrawerController({projectId:'isolated',lockedKind:'video',draft:draft as never,onClose:vi.fn(),onDraftChange:value=>{savedDraft=value}});return <><output>{c.notice}</output><DeclaredModelParameters fields={c.declaredFields} values={c.modelParameters} onChange={c.setModelParameters}/></>}
 host=document.createElement('div');document.body.append(host);root=createRoot(host);client=new QueryClient({defaultOptions:{queries:{retry:false},mutations:{retry:false}}});
 await act(async()=>{root!.render(<QueryClientProvider client={client}><GenerationIdentityContext value={{owner:"isolated-owner",service:"https://visual.test/"}}><Harness/></GenerationIdentityContext></QueryClientProvider>);await new Promise(r=>setTimeout(r,25))});
 await act(async()=>{await new Promise(r=>setTimeout(r,25))});
}
const draft={model_id:'u06',prompt:'test shot',mode:'reference',duration:6,resolution:'720p',ratio:'16:9',reference_asset_ids:['i1','i2'],audio_asset_ids:['a1'],video_asset_ids:['v1'],workflow_parameters:{width:1024,height:768}};
const files=['i1','i2','a1','v1'].map((id,index)=>({id,display_name:id,media_kind:index<2?'image':index===2?'audio':'video',mime_type:index<2?'image/png':index===2?'audio/wav':'video/mp4',byte_size:100}));
it('restores each model settings and retains unsupported/over-limit material without selecting first N',async()=>{
 await mount(draft);await act(async()=>c.rememberPromptFiles(files as never));
 expect(c.workflowValues.width).toBe('1024');expect(c.duration).toBe(6);
 expect(c.participation.active.map(f=>f.id)).toEqual(['i1','i2','a1']);expect(c.participation.error).toContain('上限 1');expect(c.participation.reasons.v1).toContain('本次不使用');
 await act(async()=>c.changeWorkflowValues({...c.workflowValues,width:'1280'}));
 await act(async()=>c.selectModel('u17'));
 expect(c.workflowValues.width).toBeUndefined();expect(c.workflowValues.megapixels).toBe('');expect(c.participation.reasons.v1).toBeUndefined();
 await act(async()=>c.selectModel('u06'));
 expect(c.workflowValues.width).toBe('1280');expect(c.duration).toBe(6);expect(c.videoReferences).toEqual(['v1']);expect(c.references).toEqual(['i1','i2']);
 await act(async()=>{await c.submit({preventDefault(){}} as never)});expect(ports.post).not.toHaveBeenCalled();expect(c.notice).toContain('手动确认');
 await act(async()=>c.setOmittedAssetIds(['i2']));
 await act(async()=>{await c.submit({preventDefault(){}} as never);await new Promise(r=>setTimeout(r,25))});
 expect(ports.post, c.notice).toHaveBeenCalledTimes(1);
 const body=ports.post.mock.calls[0][1];expect(body.reference_asset_ids).toEqual(['i1']);expect(body.video_asset_ids).toEqual([]);expect(body.audio_asset_ids).toEqual(['a1']);expect(body.omitted_asset_ids).toEqual(expect.arrayContaining(['i2','v1']));expect(body.workflow_parameters.width).toBe(1280);
});
it('omits cleared optional workflow controls but validates supplied values before submission',async()=>{
 await mount({...draft,mode:'text',reference_asset_ids:[],audio_asset_ids:[],video_asset_ids:[]});
 await act(async()=>c.changeWorkflowValues({width:'',height:'',seed:''}));
 await act(async()=>{await c.submit({preventDefault(){}} as never)});
 expect(ports.post.mock.calls.at(-1)?.[1].workflow_parameters).toEqual({});
 ports.post.mockClear();
 await act(async()=>c.changeWorkflowValues({width:'1030'}));
 await act(async()=>{await c.submit({preventDefault(){}} as never)});
 expect(ports.post).not.toHaveBeenCalled();expect(c.notice).toContain('32');
 await act(async()=>c.selectModel('u17'));
 expect(c.duration).toBeUndefined();
 await act(async()=>{await c.submit({preventDefault(){}} as never)});
 expect(ports.post).not.toHaveBeenCalled();expect(c.notice).toContain('时长');
 await act(async()=>c.setDuration(6));
 await act(async()=>c.changeWorkflowValues({megapixels:'1.05'}));
 await act(async()=>{await c.submit({preventDefault(){}} as never)});
 expect(ports.post).not.toHaveBeenCalled();expect(c.notice).toContain('0.1');
 await act(async()=>c.changeWorkflowValues({}));
 await act(async()=>{await c.submit({preventDefault(){}} as never)});
 expect(ports.post.mock.calls.at(-1)?.[1].ratio).toBeUndefined();
 await act(async()=>c.setRatio('9:16'));
 await act(async()=>{await c.submit({preventDefault(){}} as never)});
 expect(ports.post.mock.calls.at(-1)?.[1].ratio).toBe('9:16');
});
it('leaves optional H3 parameters unset and allows clearing resolution to use the provider default',async()=>{
 const catalog=models.map(m=>m.id==='raw'?{...m,parameter_fields:Object.fromEntries(Object.entries(m.parameter_fields!).map(([key,spec])=>[key,{...spec,required:false}]))}:m);
 await mount(undefined,catalog as typeof models);
 await act(async()=>c.selectModel('raw'));
 expect(c.modelParameters).toEqual({});
 await act(async()=>c.setPrompt('test shot'));
 await act(async()=>c.setModelParameters({resolution:''}));
 await act(async()=>{await c.submit({preventDefault(){}} as never)});
 expect(ports.post.mock.calls.at(-1)?.[1].model_parameters).toEqual({});
});
it('dedicated workflow parameters replace generic resolution/ratio and do not mix old model values',async()=>{
 await mount({...draft,reference_asset_ids:[],audio_asset_ids:[],video_asset_ids:[],mode:'text'});
 await act(async()=>c.selectModel('raw'));
 expect(c.modelParameters).toEqual({duration:5,resolution:'768p竖',workflow_mode:'高质模式'});
 await act(async()=>{await c.submit({preventDefault(){}} as never);await new Promise(r=>setTimeout(r,25))});
 expect(ports.post, c.notice).toHaveBeenCalledTimes(1);const body=ports.post.mock.calls[0][1];
 expect(body.duration).toBeUndefined();expect(body.resolution).toBeUndefined();expect(body.ratio).toBeUndefined();expect(body.workflow_parameters).toBeUndefined();expect(body.model_parameters.resolution).toBe('768p竖');
});

async function reopen(catalog = models) {
 const saved = structuredClone(savedDraft);
 act(() => root!.unmount());
 root = undefined;
 client.clear();
 host.remove();
 sessionStorage.clear();
 await mount(saved, catalog);
}
it('saves and reopens H3 sizes, restores them after switching, and requires selection when a size is removed', async () => {
 await mount({...draft,reference_asset_ids:[],audio_asset_ids:[],video_asset_ids:[],mode:'text'});
 await act(async () => c.selectModel('raw'));
 await act(async () => c.setModelParameters({...c.modelParameters,resolution:'768p横'}));
 await act(async () => c.persistDraft({},true));
 expect(savedDraft).toMatchObject({resolution:'720p',model_parameters:{resolution:'768p横'}});
 await reopen();
 expect(c.modelParameters.resolution).toBe('768p横');
 await act(async () => c.selectModel('u06'));
 await act(async () => c.selectModel('raw'));
 expect(c.modelParameters.resolution).toBe('768p横');
 expect(c.notice).toBe('');
 await act(async () => { await c.submit({preventDefault(){}} as never); });
 expect(ports.post.mock.calls.at(-1)?.[1].model_parameters.resolution).toBe('768p横');
 const updated = models.map(model => model.id === 'raw' ? {...model, parameter_fields:{
   ...model.parameter_fields, resolution:{...model.parameter_fields!.resolution,choices:['768p竖']},
 }} : model);
 await reopen(updated as typeof models);
 const select = host.querySelector('[role="combobox"][aria-label="分辨率"]') as HTMLButtonElement;
 expect(select.textContent).toBe('请重新选择分辨率');
 expect(select.getAttribute('aria-invalid')).toBe('true');
 expect(c.modelParameters.resolution).toBe('768p横');
 ports.post.mockClear();
 await act(async () => { await c.submit({preventDefault(){}} as never); });
 expect(ports.post).not.toHaveBeenCalled();
 expect(c.notice).toBe('请重新选择分辨率。');
 await act(async () => c.persistDraft({},true));
 await reopen(updated as typeof models);
 const reopenedSelect = host.querySelector('[role="combobox"][aria-label="分辨率"]') as HTMLButtonElement;
 expect(reopenedSelect.textContent).toBe('请重新选择分辨率');
 await act(async () => reopenedSelect.click());
 const option = [...host.querySelectorAll<HTMLButtonElement>('[role="option"]')].find(button => button.textContent === '768p竖')!;
 await act(async () => option.click());
 expect(c.modelParameters.resolution).toBe('768p竖');
 await act(async () => { await c.submit({preventDefault(){}} as never); });
 expect(ports.post.mock.calls.at(-1)?.[1].model_parameters.resolution).toBe('768p竖');
});

it('restores ordered reference images into the two editable slots of a frames-only model', async () => {
  const base = models[2];
  const frames = {...base, video_capabilities: {...base.video_capabilities!,
    supported_modes:['frames'], reference_limits:{image:2,audio:0,video:0},
    reference_minimums:{image:2}, supports_prompt:true, prompt_required:true}};
  await mount({...draft, model_id:'raw', reference_asset_ids:['i2','i1'], audio_asset_ids:[], video_asset_ids:[]}, [frames]);
  await act(async()=>c.rememberPromptFiles(files as never));
  expect(c.videoMode).toBe('frames');
  expect([c.effectiveFirstFrame,c.effectiveLastFrame]).toEqual(['i2','i1']);
  await act(async()=>{await c.submit({preventDefault(){}} as never)});
  expect(ports.post.mock.calls.at(-1)?.[1]).toMatchObject({
    first_frame_asset_id:'i2',last_frame_asset_id:'i1',reference_asset_ids:[],mode:'frames',
  });
});

it('opens required media slots on a promptless workflow and omits inherited text and video settings', async () => {
  const base = models[2];
  const motion = {...base, parameter_fields:{resolution:base.parameter_fields!.resolution}, video_capabilities:{
    ...base.video_capabilities!,supported_modes:['reference'], reference_limits:{image:1,audio:0,video:1},
    reference_minimums:{image:1,video:1},supports_prompt:false,prompt_required:false}};
  await mount({...draft, model_id:'raw', reference_asset_ids:[],video_asset_ids:[],audio_asset_ids:[]},[motion] as typeof models);
  expect(c.videoMode).toBe('reference');
  await act(async()=>{await c.submit({preventDefault(){}} as never)});
  expect(ports.post).not.toHaveBeenCalled();
  await act(async()=>{c.rememberPromptFiles(files as never);c.setReferences(['i1']);c.setVideoReferences(['v1']);});
  await act(async()=>{await c.submit({preventDefault(){}} as never)});
  const body=ports.post.mock.calls.at(-1)?.[1];
  expect(body).toMatchObject({mode:'reference',prompt:'',reference_asset_ids:['i1'],video_asset_ids:['v1']});
  expect(body.duration).toBeUndefined();
  expect(body.model_parameters.duration).toBeUndefined();
});

it('validates lip-sync media without dropping the prompt when switching back', async () => {
  const lipSync = {...models[2], id:'lip-sync', video_capabilities:{
    ...models[2].video_capabilities!, supported_modes:['reference'],
    reference_limits:{image:1,audio:1,video:0}, reference_minimums:{image:1,audio:1},
    supports_prompt:false, prompt_required:false,
  }};
  await mount({...draft, model_id:'raw', reference_asset_ids:['i1','i2'], audio_asset_ids:[], video_asset_ids:[]},
    [models[2],lipSync] as typeof models);
  await act(async()=>{c.rememberPromptFiles(files as never);c.selectModel('lip-sync');});
  await act(async()=>{await c.submit({preventDefault(){}} as never)});
  expect(ports.post).not.toHaveBeenCalled();
  await act(async()=>{c.setOmittedAssetIds(['i2']);c.setAudioReferences(['a1']);});
  await act(async()=>{await c.submit({preventDefault(){}} as never)});
  expect(ports.post.mock.calls.at(-1)?.[1]).toMatchObject({prompt:'',reference_asset_ids:['i1'],audio_asset_ids:['a1']});
  await act(async()=>c.selectModel('raw'));
  expect(c.prompt).toBe(draft.prompt);
  expect(c.references).toEqual(['i1','i2']);
});

it('offers the H3 style preset in the main controls and sends the selected provider value', async () => {
  const base = models[2];
  const style = {label:'风格', type:'string', required:false,
    choices:['文戏模式-真人-文戏','漫剧模式-漫剧-武戏'], default:'文戏模式-真人-文戏'};
  const catalog = [{...base, parameter_fields:{...base.parameter_fields, style_preset:style}}];
  await mount({...draft, model_id:'raw', mode:'text', reference_asset_ids:[], audio_asset_ids:[], video_asset_ids:[]}, catalog as typeof models);
  await act(async () => { await c.submit({preventDefault(){}} as never); });
  expect(ports.post.mock.calls.at(-1)?.[1].model_parameters).not.toHaveProperty('style_preset');
  const select = host.querySelector<HTMLButtonElement>('[role="combobox"][aria-label="风格"]')!;
  expect(select.closest('details')).toBeNull();
  await act(async () => select.click());
  const option = [...host.querySelectorAll<HTMLButtonElement>('[role="option"]')].find(button => button.textContent === style.choices[1])!;
  await act(async () => option.click());
  await act(async () => { await c.submit({preventDefault(){}} as never); });
  expect(ports.post.mock.calls.at(-1)?.[1].model_parameters.style_preset).toBe(style.choices[1]);
});

it('migrates U17 draft values to the gateway fields and preserves fraction precision on submit', async () => {
  const base = models[2];
  const fields = {
    duration: {type:'number',label:'时长（秒）',minimum:4,maximum:15,step:1,required:true},
    ratio:{type:'string',label:'画幅',choices:['16:9','9:16'],default:'16:9',required:false},
    megapixels:{type:'number',label:'像素量（MP）',default:0.9,required:false},
    upscale_factor:{type:'number',label:'放大倍率',default:1.5,required:false},
  };
  const model = {...base, parameter_fields:fields};
  await mount({...draft,model_id:'raw',mode:'text',ratio:'9:16',workflow_parameters:{megapixels:1.05,upscale_factor:2.25},
    model_parameters:{},reference_asset_ids:[],video_asset_ids:[],audio_asset_ids:[]}, [model] as unknown as typeof models);
  expect(c.modelParameters).toEqual({duration:6,ratio:'9:16',megapixels:1.05,upscale_factor:2.25});
  await act(async () => { await c.submit({preventDefault(){}} as never); });
  const request = ports.post.mock.calls.at(-1)?.[1];
  expect(request.model_parameters).toEqual(c.modelParameters);
  expect(request).not.toHaveProperty('workflow_parameters');
});

it('selects declared defaults from the real options without synthetic default entries', async () => {
 const base = models[2];
 const fields = {
  workflow_mode:{label:'生成模式',type:'string',required:false,choices:['高速模式','高质模式'],default:'高质模式'},
  resolution:{label:'分辨率',type:'string',required:false,choices:['768p竖','768p横'],default:'768p竖'},
  style_preset:{label:'风格',type:'string',required:false,choices:['写实','动漫'],default:'动漫'},
  ratio:{label:'画幅',type:'string',required:false,choices:['16:9','9:16'],default:'16:9'},
 };
 await mount({...draft,model_id:'raw',mode:'text',model_parameters:{},reference_asset_ids:[],audio_asset_ids:[],video_asset_ids:[]},
  [{...base,parameter_fields:fields}] as typeof models);
 for(const spec of Object.values(fields)){
  const select=host.querySelector<HTMLButtonElement>(`[role="combobox"][aria-label="${spec.label}"]`)!;
  expect(select.textContent).toBe(spec.default);
  await act(async()=>select.click());
  expect([...host.querySelectorAll('[role="option"]')].map(option=>option.textContent)).toEqual(spec.choices);
  await act(async()=>select.click());
 }
 const select=host.querySelector<HTMLButtonElement>('[role="combobox"][aria-label="生成模式"]')!;
 await act(async()=>select.click());
 const option=[...host.querySelectorAll<HTMLButtonElement>('[role="option"]')].find(option=>option.textContent==='高速模式')!;
 await act(async()=>option.click());
 await act(async()=>{await c.submit({preventDefault(){}} as never)});
 expect(ports.post.mock.calls.at(-1)?.[1].model_parameters.workflow_mode).toBe('高速模式');
});
