// @vitest-environment jsdom
import {act} from 'react';
import {createRoot, type Root} from 'react-dom/client';
import {QueryClient,QueryClientProvider} from '@tanstack/react-query';
import {afterEach,expect,it,vi} from 'vitest';
import {SessionContext, type SessionContextValue} from '../src/app/StudioSession';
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
 await act(async()=>{root!.render(<QueryClientProvider client={client}><SessionContext value={{me:{user:{id:"isolated-owner"}},refresh:vi.fn(),logout:vi.fn()} as unknown as SessionContextValue}><Harness/></SessionContext></QueryClientProvider>);await new Promise(r=>setTimeout(r,25))});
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
 expect(c.workflowValues.width).toBeUndefined();expect(c.workflowValues.megapixels).toBe('0.9');expect(c.participation.reasons.v1).toBeUndefined();
 await act(async()=>c.selectModel('u06'));
 expect(c.workflowValues.width).toBe('1280');expect(c.duration).toBe(6);expect(c.videoReferences).toEqual(['v1']);expect(c.references).toEqual(['i1','i2']);
 await act(async()=>{await c.submit({preventDefault(){}} as never)});expect(ports.post).not.toHaveBeenCalled();expect(c.notice).toContain('手动确认');
 await act(async()=>c.setOmittedAssetIds(['i2']));
 await act(async()=>{await c.submit({preventDefault(){}} as never);await new Promise(r=>setTimeout(r,25))});
 expect(ports.post, c.notice).toHaveBeenCalledTimes(1);
 const body=ports.post.mock.calls[0][1];expect(body.reference_asset_ids).toEqual(['i1']);expect(body.video_asset_ids).toEqual([]);expect(body.audio_asset_ids).toEqual(['a1']);expect(body.omitted_asset_ids).toEqual(expect.arrayContaining(['i2','v1']));expect(body.workflow_parameters.width).toBe(1280);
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
 const select = host.querySelector('select[aria-label="分辨率"]') as HTMLSelectElement;
 expect(select.selectedOptions[0].textContent).toBe('请重新选择分辨率');
 expect(select.getAttribute('aria-invalid')).toBe('true');
 expect(c.modelParameters.resolution).toBe('768p横');
 ports.post.mockClear();
 await act(async () => { await c.submit({preventDefault(){}} as never); });
 expect(ports.post).not.toHaveBeenCalled();
 expect(c.notice).toBe('请重新选择分辨率。');
 await act(async () => c.persistDraft({},true));
 await reopen(updated as typeof models);
 expect((host.querySelector('select[aria-label="分辨率"]') as HTMLSelectElement).selectedOptions[0].textContent).toBe('请重新选择分辨率');
 await act(async () => c.setModelParameters({...c.modelParameters,resolution:'768p竖'}));
 await act(async () => { await c.submit({preventDefault(){}} as never); });
 expect(ports.post.mock.calls.at(-1)?.[1].model_parameters.resolution).toBe('768p竖');
});
