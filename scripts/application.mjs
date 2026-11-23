/** Own independent process; the DSH adapter never spawns or stops it. */
import { spawn, execFileSync } from "node:child_process";
import { mkdir, readFile, writeFile, open, unlink } from "node:fs/promises";
import { fileURLToPath } from "node:url";
const root = fileURLToPath(new URL("../", import.meta.url));
const state = root + ".runtime/application",
  record = root + ".runtime/process.json";
const python = root + ".runtime/venv/bin/python";
const command = process.argv[2] || "status";
const args = ["-m", "fpl_visual.cli"];
async function ready() {
  try {
    const r = await fetch("http://127.0.0.1:9360/ready", {
      signal: AbortSignal.timeout(2000),
    });
    return r.ok && (await r.json()).application === "dsh-visual-workshop";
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
  const log = await open(root + ".runtime/application.log", "a", 0o600);
  const child = spawn(python, [...args, "serve", "--state-root", state], {
    cwd: root,
    detached: true,
    stdio: ["ignore", log.fd, log.fd],
  });
  child.unref();
  await log.close();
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
  throw new Error("应用未就绪，请检查 .runtime/application.log。");
} else if (command === "stop") {
  const saved = JSON.parse(await readFile(record, "utf8"));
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
