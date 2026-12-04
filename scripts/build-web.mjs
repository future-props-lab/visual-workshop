import { access, cp } from "node:fs/promises";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";
const local = process.argv.includes("--local");
const root = fileURLToPath(new URL("../", import.meta.url));
const loading = root + ".runtime/assets/brand/loading/";
const loadingFiles = [
  "divergence-meter.webp",
  "dr-pepper.webp",
  "flip-phone.webp",
  "gel-banana.webp",
  "kurisu-run.png",
  "kurisu-run.webm",
  "kurisu-run.webp",
  "loading-dial.svg",
  "metal-upa.webp",
  "phonewave.webp",
  "pocket-watch.webp",
  "time-machine.webp",
];
if (local) {
  for (const name of loadingFiles) {
    try {
      await access(loading + name);
    } catch {
      throw new Error(
        `缺少原版加载素材 ${name}，请先安装到 .runtime/assets/brand/loading/。`,
      );
    }
  }
}
const web = fileURLToPath(new URL("../web/", import.meta.url));
execFileSync(
  process.execPath,
  [web + "node_modules/typescript/bin/tsc", "--noEmit"],
  { cwd: web, stdio: "inherit" },
);
execFileSync(
  process.execPath,
  [web + "node_modules/vite/bin/vite.js", "build"],
  {
    cwd: web,
    stdio: "inherit",
    env: { ...process.env, DSH_FPL_INCLUDE_LOCAL_BRAND: local ? "1" : "0" },
  },
);
if (local) {
  await cp(root + ".runtime/assets/brand", root + ".runtime/web/brand", { recursive: true });
}

// Core assets remain separate from the product logo and are part of the built payload.
await cp(root+'.runtime/core-source/web/public/providers', root+'.runtime/web/core-assets/providers', {recursive:true});
if (local) await cp(root+'.runtime/core-source/.runtime/assets/brand', root+'.runtime/web/core-assets/brand', {recursive:true});

await cp(root+'.runtime/core-source/web/public/providers', root+'.runtime/web/providers', {recursive:true});

await cp(root + "src/icon.svg", root + ".runtime/web/app-icon.svg");
