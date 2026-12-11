import { acquireLifecycleLock } from "./launcher-lock.mjs";
import { createServer } from "node:net";
import { createHash } from "node:crypto";
/** Public provider lifecycle used by both CLI and the DSH plugin switch. */
import { spawn, execFileSync } from "node:child_process";
import {
  mkdir,
  readFile,
  writeFile,
  open,
  unlink,
  access,
} from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { dirname } from "node:path";
const root = fileURLToPath(new URL("../", import.meta.url));
const python = root + ".runtime/venv/bin/python";
const position = process.argv.indexOf("--state-root");
const state =
  position >= 0
    ? process.argv[position + 1]
    : JSON.parse(
        execFileSync(python, ["-m", "fpl_visual.cli", "storage-location"], {
          cwd: root,
          encoding: "utf8",
        }),
      ).root;
const legacyState = root + ".runtime/application";
const record =
  state === legacyState
    ? root + ".runtime/process.json"
    : state + "/.service/process.json";
const command = process.argv[2] || "status";
const portPosition = process.argv.indexOf("--port");
const port = portPosition >= 0 ? Number(process.argv[portPosition + 1]) : 9360;
if (!Number.isInteger(port) || port < 1024 || port > 65535)
  throw new Error("服务端口必须在 1024–65535 之间");
const args = ["-m", "fpl_visual.cli"];
async function ready() {
  try {
    const r = await fetch(`http://127.0.0.1:${port}/ready`, {
      signal: AbortSignal.timeout(2000),
    });
    const value = r.ok ? await r.json() : null;
    if (value?.application !== "dsh-visual-workshop") return false;
    if (value.storage_root_id)
      return (
        value.storage_root_id ===
        createHash("sha256").update(state).digest("hex")
      );
    try {
      const saved = JSON.parse(await readFile(record, "utf8"));
      const line = execFileSync(
        "ps",
        ["-p", String(saved.pid), "-o", "command="],
        { encoding: "utf8" },
      );
      return (
        saved.state === state &&
        line.includes("fpl_visual.cli serve --state-root " + state) &&
        (line.trim().endsWith("--state-root " + state) ||
          line.includes("--state-root " + state + " --port " + port))
      );
    } catch {
      return false;
    }
  } catch {
    return false;
  }
}
async function run() {
  if (command === "start") {
    if (process.argv.includes("--from-plugin")) {
      let parent = state;
      while (true) {
        try {
          await access(parent + "/.storage-paused");
          throw new Error("存储迁移维护中，暂时不能从插件启动服务");
        } catch (error) {
          if (error.code !== "ENOENT") throw error;
        }
        const next = dirname(parent);
        if (next === parent) break;
        parent = next;
      }
    }
    if (await ready()) {
      console.log("视觉创作工坊 已运行。");
      return;
    }
    const socket = createServer();
    await new Promise((resolve, reject) => {
      socket.once("error", () =>
        reject(new Error("端口 " + port + " 已占用或服务不属于当前存储目录")),
      );
      socket.listen(port, "127.0.0.1", resolve);
    });
    await new Promise((resolve) => socket.close(resolve));
    await mkdir(root + ".runtime", { recursive: true });
    execFileSync(
      python,
      [...args, "init", "--state-root", state, "--port", String(port)],
      {
        cwd: root,
        stdio: "inherit",
      },
    );
    await mkdir(state + "/.service", { recursive: true, mode: 0o700 });
    const log = await open(state + "/.service/application.log", "a", 0o600);
    const child = spawn(
      python,
      [...args, "serve", "--state-root", state, "--port", String(port)],
      {
        cwd: root,
        detached: true,
        stdio: ["ignore", log.fd, log.fd],
      },
    );
    child.unref();
    await log.close();
    await mkdir(dirname(record), { recursive: true, mode: 0o700 });
    await writeFile(record, JSON.stringify({ pid: child.pid, state, port }), {
      mode: 0o600,
    });
    const deadline = Date.now() + 30000;
    while (Date.now() < deadline) {
      if (await ready()) {
        console.log("视觉创作工坊 已就绪：9360");
        return;
      }
      if (child.exitCode !== null) break;
      await new Promise((r) => setTimeout(r, 200));
    }
    if (child.exitCode === null) {
      child.kill("SIGTERM");
      await new Promise((resolve) => {
        const timer = setTimeout(resolve, 15000);
        child.once("exit", () => {
          clearTimeout(timer);
          resolve();
        });
      });
    }
    if (child.exitCode !== null)
      await unlink(record).catch((error) => {
        if (error.code !== "ENOENT") throw error;
      });
    throw new Error(
      "应用未就绪，请检查应用存储目录下的 .service/application.log。",
    );
  } else if (command === "stop") {
    let saved;
    try {
      saved = JSON.parse(await readFile(record, "utf8"));
    } catch (error) {
      if (error.code === "ENOENT" && !(await ready())) {
        console.log("应用未启动。");
        return;
      }
      throw error;
    }
    if (saved.port && saved.port !== port)
      throw new Error("启动登记的端口不同，拒绝停止。");
    if (saved.state !== state) throw new Error("启动登记不属于此存储目录。");
    let line = "";
    try {
      line = execFileSync("ps", ["-p", String(saved.pid), "-o", "command="], {
        encoding: "utf8",
      });
    } catch {}
    if (
      line &&
      line.includes("fpl_visual.cli serve --state-root " + state) &&
      (line.trim().endsWith("--state-root " + state) ||
        line.includes("--state-root " + state + " --port " + port))
    ) {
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
    const running = await ready();
    let saved = {};
    try {
      saved = JSON.parse(await readFile(record, "utf8"));
    } catch {}
    console.log(
      JSON.stringify({
        application: "dsh-visual-workshop",
        ready: running,
        pid: running ? saved.pid : null,
      }),
    );
  } else
    execFileSync(python, [...args, command, ...process.argv.slice(3)], {
      cwd: root,
      stdio: "inherit",
    });
}
const release = ["start", "stop"].includes(command)
  ? await acquireLifecycleLock(record + ".lock", process.env.DSH_FPL_LOCK_PYTHON || python)
  : async () => {};
try {
  await run();
} finally {
  await release();
}
