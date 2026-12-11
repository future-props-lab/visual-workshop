/** Normal product lifecycle: use the explicit Go manifest, including its engines. */
import {spawn} from 'node:child_process';
import {fileURLToPath} from 'node:url';
const args=process.argv.slice(2),legacy=args.includes('--legacy-python');
const forwarded=args.filter(value=>value!=='--legacy-python'&&(legacy||value!=='--from-plugin'));
const target=fileURLToPath(new URL(legacy?'./application-legacy-python.mjs':'./local-source.mjs',import.meta.url));
if(!legacy&&process.env.FPL_VISUAL_SOURCE_RUNTIME&&!forwarded.includes('--runtime'))forwarded.push('--runtime',process.env.FPL_VISUAL_SOURCE_RUNTIME);
const child=spawn(process.execPath,[target,...forwarded],{stdio:'inherit',env:process.env});
const code=await new Promise((resolve,reject)=>{child.once('error',reject);child.once('exit',code=>resolve(code??1))});
process.exitCode=code;
