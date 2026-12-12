import {applicationBuild,coreUISource} from "@fpl/core-ui/build";
import {bootLoading} from "./boot-loading-plugin";
import {defineConfig} from 'vite';
import react from '@vitejs/plugin-react';
import vue from '@vitejs/plugin-vue';
import tailwind from '@tailwindcss/vite';
import {fileURLToPath,URL} from 'node:url';
export default defineConfig({define:{"import.meta.env.VITE_FPL_LOCAL_BRAND":JSON.stringify(process.env.DSH_FPL_INCLUDE_LOCAL_BRAND || "0")},plugins:[coreUISource({root:fileURLToPath(new URL("../.runtime/core-source",import.meta.url))}),applicationBuild({application:"dsh-visual-workshop"}),bootLoading(),react(),vue(),tailwind()],resolve:{dedupe:['@fpl/http-errors','react','react-dom'],alias:Object.fromEntries(Object.entries({'@app':'app','@features':'features','@platform':'platform','@shared':'shared','@generated':'generated'}).map(([k,v])=>[k,fileURLToPath(new URL('./src/'+v,import.meta.url))]))},build:{outDir:'../.runtime/web',emptyOutDir:true,manifest:true},server:{strictPort:true,proxy:{'/v1':{target:'http://127.0.0.1:9361',ws:true}}}});
