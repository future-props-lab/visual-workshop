/** Stage a distributable adapter, optionally adding the user's local app avatar. */
import { cp, mkdir, readFile, writeFile, rm, access } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { execFileSync } from "node:child_process";
const root = fileURLToPath(new URL("../", import.meta.url));
const meta = JSON.parse(await readFile(root + "package.json", "utf8"));
const slug = meta.name.split("/")[1],
  alias = slug.slice(4),
  target = root + ".runtime/plugin-package";
await rm(target, { recursive: true, force: true });
await mkdir(target, { recursive: true });
for (const name of [
  "src",
  "locale",
  "docs/PLUGIN.md",
  "docs/PLUGIN.zh.md",
  "README.md",
  "cordis.patch.yml",
]) {
  await mkdir(target + "/" + name.split("/").slice(0, -1).join("/"), {
    recursive: true,
  });
  await cp(root + name, target + "/" + name, { recursive: true });
}
try {
  const icon = root + ".runtime/assets/brand/" + alias + "-mark.png";
  await access(icon);
  await cp(icon, target + "/src/icon.png");
  meta.icon = "./src/icon.png";
} catch (error) {
  if (error.code !== "ENOENT") throw error;
}
await writeFile(
  target + "/src/service-installation.json",
  JSON.stringify(
    { version: 1, id: slug, repository: root, port: 9360 },
    null,
    2,
  ) + "\n",
);
await writeFile(target + "/package.json", JSON.stringify(meta, null, 2) + "\n");
await mkdir(root + ".runtime/packages", { recursive: true });
execFileSync(
  "pnpm",
  ["pack", "--pack-destination", root + ".runtime/packages"],
  { cwd: target, stdio: "inherit" },
);
