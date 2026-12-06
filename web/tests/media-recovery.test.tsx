// @vitest-environment jsdom
import {act} from 'react';import {createRoot,type Root} from 'react-dom/client';import {beforeEach,afterEach,it,expect,vi} from 'vitest';
import {useApiBlobUrl} from '../src/platform/api/useApiBlobUrl';import {fetchApiBlob} from '../src/platform/api/client';
vi.mock('../src/platform/api/client',()=>({fetchApiBlob:vi.fn()}));
Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});let root:Root,host:HTMLDivElement;
function Media(){const media=useApiBlobUrl('/v1/files/synthetic/content');return <output>{media.error?'failed':media.url||'loading'}</output>}
const settle=()=>act(async()=>{await new Promise(r=>setTimeout(r,0))});
beforeEach(()=>{vi.clearAllMocks();host=document.createElement('div');document.body.append(host);root=createRoot(host);Object.defineProperty(URL,'createObjectURL',{configurable:true,value:vi.fn(()=> 'blob:healthy-original')});Object.defineProperty(URL,'revokeObjectURL',{configurable:true,value:vi.fn()})});
afterEach(async()=>{await act(async()=>root.unmount());host.remove()});
it('retries an errored read only after source readiness and recovers its media',async()=>{
 vi.mocked(fetchApiBlob).mockRejectedValueOnce(Error('application updating')).mockResolvedValue(new Blob(['bytes'],{type:'video/mp4'}));await act(async()=>root.render(<Media/>));await settle();expect(host.textContent).toBe('failed');expect(fetchApiBlob).toHaveBeenCalledTimes(1);
 await act(async()=>window.dispatchEvent(new Event('fpl:media-source-ready')));await settle();expect(host.textContent).toBe('blob:healthy-original');expect(fetchApiBlob).toHaveBeenCalledTimes(2);
});
it('keeps healthy playback URLs on readiness events instead of refetching or revoking them',async()=>{
 vi.mocked(fetchApiBlob).mockResolvedValue(new Blob(['bytes']));await act(async()=>root.render(<Media/>));await settle();await act(async()=>window.dispatchEvent(new Event('fpl:media-source-ready')));await settle();expect(fetchApiBlob).toHaveBeenCalledTimes(1);expect(URL.revokeObjectURL).not.toHaveBeenCalled();expect(host.textContent).toBe('blob:healthy-original');
});
it('removes the readiness listener when the media leaves the page',async()=>{
 vi.mocked(fetchApiBlob).mockRejectedValue(Error('temporarily unavailable'));await act(async()=>root.render(<Media/>));await settle();await act(async()=>root.render(null));await act(async()=>window.dispatchEvent(new Event('fpl:media-source-ready')));expect(fetchApiBlob).toHaveBeenCalledTimes(1);
});

it('recovers a failed in-flight read that settles after the readiness event',async()=>{
 let fail!:(reason:Error)=>void;vi.mocked(fetchApiBlob).mockImplementationOnce(()=>new Promise((_ok,reject)=>{fail=reject})).mockResolvedValue(new Blob(['bytes']));await act(async()=>root.render(<Media/>));
 await act(async()=>window.dispatchEvent(new Event('fpl:media-source-ready')));await act(async()=>fail(Error('old connection closed')));await settle();expect(fetchApiBlob).toHaveBeenCalledTimes(2);expect(host.textContent).toBe('blob:healthy-original');
});
