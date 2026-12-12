import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import {
  copyFile,
  cp,
  mkdir,
  mkdtemp,
  readFile,
  rm,
  stat,
  writeFile,
} from "node:fs/promises";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";

test("packing keeps only the current connector without disturbing a running host", async (t) => {
  const parent = new URL("../.local/", import.meta.url);
  await mkdir(parent, { recursive: true });
  const cwd = await mkdtemp(join(fileURLToPath(parent), "connector-"));
  t.after(() => rm(cwd, { recursive: true, force: true }));
  const run = (cmd, ...args) =>
    execFileSync(cmd, args, { cwd, encoding: "utf8" });
  await copyFile(
    new URL("../package.json", import.meta.url),
    join(cwd, "package.json"),
  );
  await mkdir(join(cwd, "scripts"));
  await copyFile(
    new URL("../scripts/build-connector.mjs", import.meta.url),
    join(cwd, "scripts/build.mjs"),
  );
  await cp(new URL("../src", import.meta.url), join(cwd, "src"), {
    recursive: true,
    filter: (path) => !path.endsWith("/runtime"),
  });
  run(process.execPath, "scripts/build.mjs");
  const host = join(cwd, "lib/visual/index.js");
  const before = await stat(host);
  const retired = join(cwd, "lib/visual/chunk-RETIRED1.js");
  await writeFile(retired, "previous build");
  run(process.execPath, "scripts/build.mjs");
  assert.equal((await stat(host)).ino, before.ino);
  assert.equal(await readFile(retired, "utf8"), "previous build");

  const [pkg] = JSON.parse(
    run("npm", "pack", "--ignore-scripts", "--dry-run", "--json"),
  );
  const files = new Set(pkg.files.map(({ path }) => path));
  for (const name of [
    "client.js",
    "visual/index.js",
    "visual/client.js",
    "visual/tools.json",
    "visual/workflow.md",
  ])
    assert.ok(files.has("lib/" + name), name);
  assert.ok(!files.has("lib/visual/chunk-RETIRED1.js"));
});
