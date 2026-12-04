import { build } from "esbuild";
import { mkdir, readFile, writeFile, rename, readdir } from "node:fs/promises";
const metadata = JSON.parse(
  await readFile(new URL("../package.json", import.meta.url), "utf8"),
);
async function publish(path, data) {
  const next = Buffer.from(data);
  try {
    if ((await readFile(path)).equals(next)) return;
  } catch (e) {
    if (e.code !== "ENOENT") throw e;
  }
  const temp = path + ".building";
  await writeFile(temp, next);
  await rename(temp, path);
}
await mkdir("lib/visual", { recursive: true });
const host = await build({
  entryPoints: (await readdir("src/connector"))
    .filter((name) => name.endsWith(".ts") && !name.endsWith(".d.ts"))
    .map((name) => "src/connector/" + name),
  outdir: "lib/visual",
  bundle: true,
  splitting: true,
  platform: "node",
  format: "esm",
  packages: "external",
  target: "node22",
  write: false,
});
const client = await build({
  entryPoints: ["src/connector/ui.ts"],
  bundle: true,
  format: "cjs",
  platform: "browser",
  target: "es2022",
  external: ["react", "react/jsx-runtime"],
  write: false,
});
// Publish only complete successful builds; unchanged Host artifacts preserve active approvals on UI-only edits.
for (const file of host.outputFiles) await publish(file.path, file.contents);
for (const file of ["tools.json", "workflow.md"])
  await publish("lib/visual/" + file, await readFile("src/connector/" + file));
await publish(
  "lib/client.js",
  `window.__ModuleLoader__.load({id:${JSON.stringify(metadata.name)},factory:(require)=>{var module={exports:{}};var exports=module.exports;\n${client.outputFiles[0].text}\nreturn module.exports;}});\n`,
);
