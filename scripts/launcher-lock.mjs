/** An OS-owned lock releases even when its launcher crashes or is cancelled. */
import { spawn } from "node:child_process";
import { mkdir } from "node:fs/promises";
import { dirname } from "node:path";
const program = `import fcntl,os,sys
fd=os.open(sys.argv[1],os.O_CREAT|os.O_RDWR,0o600)
fcntl.flock(fd,fcntl.LOCK_EX)
sys.stdout.write("locked\\n");sys.stdout.flush()
sys.stdin.buffer.read()
os.close(fd)
`;
export async function acquireLifecycleLock(path, python) {
  await mkdir(dirname(path), { recursive: true, mode: 0o700 });
  const child = spawn(python, ["-c", program, path], {
    stdio: ["pipe", "pipe", "pipe"],
  });
  let errors = "";
  child.stderr.on("data", (chunk) => {
    errors = (errors + chunk).slice(-4096);
  });
  const exited = new Promise((resolve) => {
    child.once("exit", resolve);
    child.once("error", resolve);
  });
  try {
    await new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        child.kill("SIGTERM");
        reject(new Error("其他启动或停止操作仍在执行，请稍后重试"));
      }, 90000);
      child.once("error", (error) => {
        clearTimeout(timer);
        reject(error);
      });
      child.once("exit", (code) => {
        clearTimeout(timer);
        reject(new Error("无法取得服务启动锁，退出码 " + code));
      });
      child.stdout.once("data", (chunk) => {
        clearTimeout(timer);
        if (chunk.toString().trim() !== "locked")
          reject(new Error("服务锁协议无效"));
        else resolve();
      });
    });
  } catch (error) {
    child.stdin.destroy();
    await exited;
    throw error;
  }
  return async () => {
    child.stdin.end();
    await exited;
  };
}
