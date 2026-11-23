import { createHash } from "node:crypto";
/** Own independent process; the DSH adapter never spawns or stops it. */
import { spawn, execFileSync } from "node:child_process";
import { mkdir, readFile, writeFile, open, unlink } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { dirname } from "node:path";
const root = fileURLToPath(new URL("../", import.meta.url));
const python = root + ".runtime/venv/bin/python";
const position = process.argv.indexOf("--state-root");
const state = position >= 0 ? process.argv[position + 1] : JSON.parse(execFileSync(python, ["-m", "fpl_visual.cli", "storage-location"], {cwd:root, encoding:"utf8"})).root;
const legacyState = root + ".runtime/application";
const record = state === legacyState ? root + ".runtime/process.json" : state + "/.service/process.json";
const command = process.argv[2] || "status";
const args = ["-m", "fpl_visual.cli"];
async function ready() {
  try {
    const r = await fetch("http://127.0.0.1:9360/ready", {
      signal: AbortSignal.timeout(2000),
    });
    const value = r.ok ? await r.json() : null;
    if (value?.application !== "dsh-visual-workshop") return false;
    if (value.storage_root_id) return value.storage_root_id === createHash("sha256").update(state).digest("hex");
    try {
      const saved = JSON.parse(await readFile(record, "utf8"));
      const line = execFileSync("ps", ["-p", String(saved.pid), "-o", "command="], {encoding:"utf8"});
      return saved.state === state && line.includes("fpl_visual.cli serve") && line.includes(state);
    } catch { return false; }
  } catch {
    return false;
  }
}
if (command === "start") {
  if (await ready()) {
    console.log("视觉创作工坊 已运行。");
    process.exit(0);
  }
  await mkdir(root + ".runtime", { recursive: true });
  execFileSync(python, [...args, "init", "--state-root", state], {
    cwd: root,
    stdio: "inherit",
  });
  await mkdir(state + "/.service", {recursive:true, mode:0o700});
  const log = await open(state + "/.service/application.log", "a", 0o600);
  const child = spawn(python, [...args, "serve", "--state-root", state], {
    cwd: root,
    detached: true,
    stdio: ["ignore", log.fd, log.fd],
  });
  child.unref();
  await log.close();
  await mkdir(dirname(record), {recursive:true, mode:0o700});
  await writeFile(record, JSON.stringify({ pid: child.pid, state }), {
    mode: 0o600,
  });
  for (let i = 0; i < 100; i++) {
    if (await ready()) {
      console.log("视觉创作工坊 已就绪：9360");
      process.exit(0);
    }
    await new Promise((r) => setTimeout(r, 200));
  }
  throw new Error("应用未就绪，请检查应用存储目录下的 .service/application.log。");
} else if (command === "stop") {
  let saved;
  try { saved = JSON.parse(await readFile(record, "utf8")); }
  catch (error) { if (error.code === "ENOENT" && !(await ready())) {console.log("应用未启动。");process.exit(0);} throw error; }
  if (saved.state !== state) throw new Error("启动登记不属于此存储目录。");
  let line = "";
  try {
    line = execFileSync("ps", ["-p", String(saved.pid), "-o", "command="], {
      encoding: "utf8",
    });
  } catch {}
  if (line && line.includes("fpl_visual.cli serve") && line.includes(state)) {
    process.kill(saved.pid, "SIGTERM");
    let stopped = false;
    for (let attempt = 0; attempt < 150; attempt++) {
      try {
        process.kill(saved.pid, 0);
      } catch (error) {
        if (error.code === "ESRCH") {
          stopped = true;
          break;
        }
        throw error;
      }
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
    if (!stopped)
      throw new Error("应用仍在优雅停止，请稍后查看状态；没有强制中断任务。");
    console.log("应用已优雅停止。");
  } else if (line) throw new Error("PID 已被其他进程使用，拒绝停止。");
  await unlink(record);
} else if (command === "status") {
  console.log(
    JSON.stringify({
      application: "dsh-visual-workshop",
      ready: await ready(),
    }),
  );
} else
  execFileSync(python, [...args, command, ...process.argv.slice(3)], {
    cwd: root,
    stdio: "inherit",
  });
