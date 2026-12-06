// @vitest-environment jsdom
import {act} from 'react';import{createRoot,type Root}from'react-dom/client';import{QueryClient,QueryClientProvider}from'@tanstack/react-query';import{beforeEach,afterEach,it,expect,vi}from'vitest';
import{VideoOutputPreview}from'../src/features/visual-workshop/board/VideoOutputPreview';import{getVideoMediaInfo}from'../src/features/visual-workshop/api';
vi.mock('../src/features/visual-workshop/api',()=>({getVideoMediaInfo:vi.fn(),visualAssetDownloadPath:()=>'/synthetic/video'}));
vi.mock('../src/platform/api/useApiBlobUrl',()=>({useApiBlobUrl:()=>({url:'blob:healthy-video',loading:false,error:null})}));
Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});let root:Root,host:HTMLDivElement,client:QueryClient;const value={container:'MP4',codec:'h264',pixel_format:'yuv420p',alpha_channel:'absent' as const};
const settle=()=>act(async()=>{for(let i=0;i<4;i++)await new Promise(r=>setTimeout(r,0))});
const render=()=>act(async()=>root.render(<QueryClientProvider client={client}><VideoOutputPreview assetId="synthetic" background="#000000" onBackgroundChange={()=>{}}/></QueryClientProvider>));
beforeEach(()=>{vi.resetAllMocks();client=new QueryClient({defaultOptions:{queries:{retry:false,refetchOnWindowFocus:false}}});host=document.createElement('div');document.body.append(host);root=createRoot(host)});
afterEach(async()=>{await act(async()=>root.unmount());client.clear();host.remove()});
it('recovers failed format reads on readiness without replacing healthy playback',async()=>{
 vi.mocked(getVideoMediaInfo).mockRejectedValueOnce(Error('application updating')).mockResolvedValue(value);await render();await settle();expect(host.textContent).toContain('格式信息暂不可用');const video=host.querySelector('video');
 await act(async()=>window.dispatchEvent(new Event('fpl:media-source-ready')));await settle();expect(host.textContent).toContain('MP4 · H264 · 无透明通道');expect(getVideoMediaInfo).toHaveBeenCalledTimes(2);expect(host.querySelector('video')).toBe(video);expect(video?.getAttribute('src')).toBe('blob:healthy-video');
 await act(async()=>window.dispatchEvent(new Event('fpl:media-source-ready')));await settle();expect(getVideoMediaInfo).toHaveBeenCalledTimes(2);
});
it('recovers an old request that fails after the readiness notification',async()=>{
 let reject!:(error:Error)=>void;vi.mocked(getVideoMediaInfo).mockImplementationOnce(()=>new Promise((_resolve,fail)=>{reject=fail})).mockResolvedValue(value);await render();await act(async()=>window.dispatchEvent(new Event('fpl:media-source-ready')));await act(async()=>reject(Error('old connection closed')));await settle();expect(host.textContent).toContain('MP4 · H264');expect(getVideoMediaInfo).toHaveBeenCalledTimes(2);
});
it('bounds a continuing failure to one retry for each confirmed readiness generation',async()=>{
 vi.mocked(getVideoMediaInfo).mockRejectedValue(Error('still unavailable'));await render();await settle();await act(async()=>window.dispatchEvent(new Event('fpl:media-source-ready')));await settle();await settle();expect(getVideoMediaInfo).toHaveBeenCalledTimes(2);expect(host.textContent).toContain('格式信息暂不可用');
});
