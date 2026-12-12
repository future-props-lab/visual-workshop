/** Package only the native application; plugin activation never installs a Python backend. */
import {execFileSync} from 'node:child_process';
import {cp,mkdir,rm} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
const root=fileURLToPath(new URL('../',import.meta.url));
execFileSync(process.execPath,['scripts/build-connector.mjs'],{cwd:root,stdio:'inherit'});
execFileSync(process.execPath,['scripts/build-web.mjs'],{cwd:root,stdio:'inherit'});
execFileSync('python3',['scripts/release-native.py'],{cwd:root,stdio:'inherit'});
const target=root+'src/runtime';await rm(target,{recursive:true,force:true});await mkdir(target,{recursive:true});await cp(root+'.runtime/service-package',target,{recursive:true});
