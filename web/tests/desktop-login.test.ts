import {readFileSync} from 'node:fs';
import {runInNewContext} from 'node:vm';
import {afterEach,describe,expect,it,vi} from 'vitest';
import {JSDOM} from 'jsdom';
import {applicationLoginURL} from '../../../fpl-core/web/src/shared/auth/navigation';
const template=readFileSync(new URL('../../../fpl-core/packages/go/apphost/desktop_login.html',import.meta.url),'utf8');
function entry(){
 const dom=new JSDOM(template,{url:'http://127.0.0.1:19760/__desktop/login'}),document=dom.window.document;
 const script=template.match(/<script nonce="{{.Nonce}}">([\s\S]*?)<\/script>/)![1]
  .replace('{{.State}}',JSON.stringify('synthetic-initial-state'))
  .replace('{{.CSRFCookie}}',JSON.stringify('app_csrf'))
  .replace('{{.HomePath}}',JSON.stringify('/apps/visual-workshop'));
 document.getElementById('password')!.setAttribute('href','/v1/identity/authorize?application_id=dsh-visual-workshop');
 const fetch=vi.fn(),location={assign:vi.fn(),replace:vi.fn()},timeouts:Array<()=>void>=[];
 runInNewContext(script,{document,fetch,location,URL,FormData:dom.window.FormData,AbortSignal,Error,TypeError,
  addEventListener:dom.window.addEventListener.bind(dom.window),setTimeout:(fn:()=>void)=>{timeouts.push(fn);return timeouts.length},clearTimeout:vi.fn()});
 const click=()=>document.getElementById('password')!.click();
 const submit=async()=>{(document.getElementById('username') as HTMLInputElement).value='synthetic-login';(document.getElementById('credential-password') as HTMLInputElement).value='synthetic-password';document.getElementById('credentials')!.dispatchEvent(new dom.window.Event('submit',{cancelable:true}));await vi.waitFor(()=>expect(document.getElementById('sign-in')!.getAttribute('aria-busy')==='false'||location.assign.mock.calls.length>0).toBe(true));};
 return {dom,document,fetch,location,timeouts,click,submit};
}
const json=(value:unknown,ok=true)=>Promise.resolve({ok,json:async()=>value});
describe('shared desktop password entry',()=>{
 afterEach(()=>{vi.restoreAllMocks();vi.unstubAllGlobals()});
 it('keeps relative re-login on the current loopback proxy and rejects unsafe destinations',()=>{
  vi.stubGlobal('location',{origin:'http://127.0.0.1:19760'});
  expect(applicationLoginURL('/__desktop/login?state=synthetic')).toBe('http://127.0.0.1:19760/__desktop/login?state=synthetic');
  expect(applicationLoginURL('http://127.0.0.1:19310/authorize')).toBe('http://127.0.0.1:19310/authorize');
  for(const value of ['https://evil.invalid/login','javascript:alert(1)','//evil.invalid','relative-login',null])expect(()=>applicationLoginURL(value)).toThrow();
 });
 it('opens and leaves the password form without a network request or locking local entry',()=>{
  const a=entry();a.click();expect(a.document.getElementById('credentials')!.hidden).toBe(false);expect(a.fetch).not.toHaveBeenCalled();a.click();expect(a.document.getElementById('credentials')!.hidden).toBe(true);expect((a.document.getElementById('local') as HTMLButtonElement).disabled).toBe(false);a.dom.window.close();
 });
 it('authenticates with the identity endpoint and returns through the current proxy origin',async()=>{
  const a=entry();a.fetch.mockImplementation((path:string)=>json(path.includes('challenge')?{state:'synthetic-renewed-state'}:{owner:{id:'synthetic-owner'}}));a.click();await a.submit();
  expect(a.fetch.mock.calls.map(x=>x[0])).toEqual(['/__desktop/challenge','/v1/identity/login']);expect(JSON.parse(a.fetch.mock.calls[1][1].body)).toEqual({username:'synthetic-login',password:'synthetic-password'});
  expect(a.location.assign).toHaveBeenCalledWith('http://127.0.0.1:19760/v1/identity/authorize?application_id=dsh-visual-workshop&state=synthetic-renewed-state');expect((a.document.getElementById('credential-password') as HTMLInputElement).value).toBe('');a.dom.window.close();
 });
 it('shows invalid credentials and allows retry and return to local entry',async()=>{
  const a=entry();a.fetch.mockImplementation((path:string)=>path.includes('challenge')?json({state:'synthetic-renewed-state'}):json({detail:'账号或密码错误'},false));a.click();await a.submit();expect(a.document.getElementById('error')!.textContent).toBe('账号或密码错误');expect((a.document.getElementById('sign-in') as HTMLButtonElement).disabled).toBe(false);a.click();expect(a.document.getElementById('local-options')!.hidden).toBe(false);a.dom.window.close();
 });
 it('recovers after timeout without submitting credentials',async()=>{
  const a=entry();a.fetch.mockRejectedValue(Object.assign(new Error('timeout'),{name:'TimeoutError'}));a.click();await a.submit();expect(a.document.getElementById('error')!.textContent).toContain('连接超时');expect(a.fetch).toHaveBeenCalledTimes(1);expect((a.document.getElementById('sign-in') as HTMLButtonElement).disabled).toBe(false);a.dom.window.close();
 });
 it('recovers if the native shell refuses navigation',async()=>{
  const a=entry();a.fetch.mockImplementation((path:string)=>json(path.includes('challenge')?{state:'synthetic-renewed-state'}:{}));a.click();await a.submit();a.timeouts.at(-1)!();expect(a.document.getElementById('error')!.textContent).toContain('页面未能打开');expect((a.document.getElementById('sign-in') as HTMLButtonElement).disabled).toBe(false);a.dom.window.close();
 });
});
