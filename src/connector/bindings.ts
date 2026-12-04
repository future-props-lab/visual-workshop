import { mkdir, readFile, writeFile, rename, rm } from "node:fs/promises";
import { setTimeout as delay } from "node:timers/promises";
import { join } from "node:path";
import { homedir } from "node:os";
import { createHash, randomUUID } from "node:crypto";
export interface Binding {
  project_id: string;
  node_id?: string;
  tasks: string[];
  displayed_outputs?: string[];
}
export class Bindings {
  constructor(
    readonly directory = join(
      homedir(),
      "Library/Application Support/DSH-FPL-Runtime/connectors/visual-bindings",
    ),
  ) {}
  file(session: string, identity: string) {
    if (!session) throw new Error("缺少 Harness 会话标识");
    return join(
      this.directory,
      createHash("sha256")
        .update(session + "\0" + identity)
        .digest("hex") + ".json",
    );
  }
  async get(session: string, identity: string): Promise<Binding | undefined> {
    try {
      return JSON.parse(await readFile(this.file(session, identity), "utf8"));
    } catch (error: any) {
      if (error.code === "ENOENT") return undefined;
      throw error;
    }
  }
  private async read(path: string): Promise<Binding | undefined> {
    try {
      return JSON.parse(await readFile(path, "utf8"));
    } catch (error: any) {
      if (error.code === "ENOENT") return undefined;
      throw error;
    }
  }
  private async write(target: string, binding: Binding) {
    const tmp = target + "." + randomUUID();
    try {
      await writeFile(tmp, JSON.stringify(binding), {
        mode: 0o600,
        flag: "wx",
      });
      await rename(tmp, target);
    } finally {
      await rm(tmp, { force: true });
    }
  }
  private projectFile(path: string, project: string) {
    return (
      path +
      "." +
      createHash("sha256").update(project).digest("hex") +
      ".project"
    );
  }
  private async update<T>(
    session: string,
    identity: string,
    run: (path: string) => Promise<T>,
  ) {
    await mkdir(this.directory, { recursive: true, mode: 0o700 });
    const path = this.file(session, identity),
      lock = path + ".lock";
    const deadline = Date.now() + 5000;
    // Exclude other host instances too. Never steal a live writer's lock on a timer.
    for (;;) {
      try {
        await mkdir(lock, { mode: 0o700 });
        break;
      } catch (error: any) {
        if (error.code !== "EEXIST") throw error;
        if (Date.now() >= deadline)
          throw new Error("绑定更新锁不可用，请核实其他进程是否仍在写入。");
        await delay(10);
      }
    }
    try {
      return await run(path);
    } finally {
      await rm(lock, { recursive: true });
    }
  }
  async set(session: string, identity: string, binding: Binding) {
    return this.update(session, identity, async (path) => {
      const current = await this.read(path);
      const saved = await this.read(this.projectFile(path, binding.project_id));
      const previous =
        current?.project_id === binding.project_id ? current : saved;
      const next = {
        ...binding,
        tasks: [
          ...new Set([
            ...(saved?.tasks || []),
            ...(previous?.tasks || []),
            ...binding.tasks,
          ]),
        ],
        displayed_outputs: [
          ...new Set([
            ...(saved?.displayed_outputs || []),
            ...(previous?.displayed_outputs || []),
            ...(binding.displayed_outputs || []),
          ]),
        ],
      };
      await this.write(this.projectFile(path, binding.project_id), next);
      await this.write(path, next);
      return next;
    });
  }
  /** Late receipts belong to their original project, never to the current selection. */
  async record(
    session: string,
    identity: string,
    project: string,
    field: "tasks" | "displayed_outputs",
    id: string,
  ) {
    return this.update(session, identity, async (path) => {
      const current = await this.read(path),
        projectPath = this.projectFile(path, project);
      const saved = await this.read(projectPath);
      const previous = current?.project_id === project ? current : saved;
      const next: Binding = {
        ...(previous || { project_id: project, tasks: [] }),
        tasks: [
          ...new Set([...(saved?.tasks || []), ...(previous?.tasks || [])]),
        ],
        displayed_outputs: [
          ...new Set([
            ...(saved?.displayed_outputs || []),
            ...(previous?.displayed_outputs || []),
          ]),
        ],
        [field]: [
          ...new Set([
            ...(saved?.[field] || []),
            ...(previous?.[field] || []),
            id,
          ]),
        ],
      };
      await this.write(projectPath, next);
      if (current?.project_id === project) await this.write(path, next);
    });
  }
}
