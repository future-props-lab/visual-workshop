import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:net";
import { execFile, execFileSync } from "node:child_process";
import { promisify } from "node:util";
import { mkdtemp, mkdir, readFile, writeFile, rm } from "node:fs/promises";
import { fileURLToPath } from "node:url";
const execute = promisify(execFile),
  root = fileURLToPath(new URL("../", import.meta.url));
test("stop waits for an owned delayed process before immediate restart", async () => {
  execFileSync("git", ["check-ignore", root + ".local/launcher-tests"], {
    cwd: root,
    stdio: "ignore",
  });
  await mkdir(root + ".local/launcher-tests", { recursive: true });
  const temporary = await mkdtemp(root + ".local/launcher-tests/run-");
  const socket = createServer();
  await new Promise((r) => socket.listen(0, "127.0.0.1", r));
  const port = socket.address().port;
  await new Promise((r) => socket.close(r));
  await writeFile(
    temporary + "/package.json",
    JSON.stringify({ type: "commonjs" }),
  );
  await mkdir(temporary + "/scripts");
  await mkdir(temporary + "/.runtime/venv/bin", { recursive: true });
  const source = (
    await readFile(root + "scripts/application-legacy-python.mjs", "utf8")
  ).replace(
    "http://127.0.0.1:9360/ready",
    "http://127.0.0.1:" + port + "/ready",
  );
  await writeFile(temporary + "/scripts/application.mjs", source);
  await writeFile(
    temporary + "/scripts/launcher-lock.mjs",
    await readFile(root + "scripts/launcher-lock.mjs", "utf8"),
  );
  await writeFile(
    temporary + "/.runtime/venv/bin/python",
    `#!/usr/bin/env node
if(process.argv.includes('-c')){const r=require('node:child_process').spawnSync('/usr/bin/python3',process.argv.slice(2),{stdio:'inherit'});process.exit(r.status??1)}
if(process.argv.includes('init'))process.exit(0);
const server=require('node:http').createServer((_q,r)=>r.end(JSON.stringify({application:'dsh-visual-workshop',status:'ready'})));
process.on('SIGTERM',()=>setTimeout(()=>process.exit(0),750));
server.listen(${port},'127.0.0.1');
`,
    { mode: 0o700 },
  );
  const run = (command) =>
    execute(
      process.execPath,
      [
        "scripts/application.mjs",
        command,
        "--port",
        String(port),
        "--state-root",
        temporary + "/应用 数据",
      ],
      {
        cwd: temporary,
      },
    );
  try {
    await run("start");
    const started = Date.now();
    await run("stop");
    assert.ok(
      Date.now() - started >= 650,
      "stop returned before the owned process exited",
    );
    await run("start");
    await new Promise((r) => setTimeout(r, 900));
    assert.equal(
      JSON.parse((await run("status")).stdout).ready,
      true,
      "restart incorrectly reused the exiting process",
    );
  } finally {
    try {
      await run("stop");
    } finally {
      await rm(temporary, { recursive: true });
    }
  }
});
