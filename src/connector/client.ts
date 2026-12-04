import { outputMediaClient } from "../output-media.mjs";
import { readFileSync, lstatSync } from "node:fs";
import { readFile, lstat } from "node:fs/promises";
import { homedir } from "node:os";
import { join, resolve, relative } from "node:path";
import { createHash } from "node:crypto";
export interface Config {
  ensureService?: () => Promise<unknown> | undefined;
  registerApplication?: boolean;
  registerSkill?: boolean;
  endpoint?: string;
  credentialFile?: string;
  /** Core's public installation port supplies the current app-owned credential path. */
  credentialFileProvider?: () => Promise<string | undefined>;
  bindingDirectory?: string;
  connectionFile?: string;
}
/** One locator resolution shared by lifecycle, native tools and enhanced transport. */
export function connectionOptions(config: Config): Config {
  if ((!config.endpoint || !config.credentialFile) && !config.credentialFileProvider) {
    const receipt =
      config.connectionFile ||
      join(
        homedir(),
        "Library/Application Support/DSH-FPL-Runtime/connectors/visual-connection.json",
      );
    try {
      const stat = lstatSync(receipt);
      if (!stat.isFile() || stat.isSymbolicLink() || stat.mode & 0o077)
        throw new Error("连接设置必须仅所有者可读");
      const saved = JSON.parse(readFileSync(receipt, "utf8"));
      if (
        typeof saved.endpoint !== "string" ||
        typeof saved.credentialFile !== "string"
      )
        throw new Error("连接设置无效");
      config = {
        ...saved,
        ...Object.fromEntries(
          Object.entries(config).filter(([, v]) => v !== undefined),
        ),
      };
    } catch (error: any) {
      if (error.code !== "ENOENT") throw error;
    }
  }
  return config;
}
export class WorkshopClient {
  readonly endpoint: URL;
  constructor(readonly config: Config) {
    this.config = connectionOptions(config);
    this.endpoint = new URL(this.config.endpoint || "http://127.0.0.1:9360");
    if (
      this.endpoint.protocol !== "http:" ||
      this.endpoint.hostname !== "127.0.0.1" ||
      this.endpoint.username ||
      this.endpoint.password ||
      this.endpoint.pathname !== "/" ||
      this.endpoint.search ||
      this.endpoint.hash
    )
      throw new Error("工坊地址必须是 http://127.0.0.1:<port>");
  }
  async credentials() {
    let file = this.config.credentialFile;
    if (!file && this.config.credentialFileProvider) {
      file = await this.config.credentialFileProvider();
      if (!file) throw new Error("应用尚未提供已确认的凭据位置，请完成服务连接与插件授权。");
    }
    if (!file) {
      const locator =
        process.env.DSH_FPL_STORAGE_CONFIG ||
        join(homedir(), "Library/Preferences/dsh-fpl-storage.json");
      await this.privateFile(locator);
      const storage = JSON.parse(await readFile(locator, "utf8"));
      const marker = JSON.parse(
        await readFile(join(storage.root, ".dsh-fpl-storage.json"), "utf8"),
      );
      if (
        storage.version !== 1 ||
        !storage.instance ||
        marker.instance !== storage.instance
      )
        throw new Error("工坊存储不可用");
      file = join(storage.root, "workshops/dsh-visual-workshop/plugin.json");
      if (relative(resolve(storage.root), resolve(file)).startsWith(".."))
        throw new Error("工坊存储路径无效");
    }
    await this.privateFile(file!);
    const value = JSON.parse(await readFile(file!, "utf8"));
    if (
      value.endpoint !== this.endpoint.origin ||
      typeof value.token !== "string" ||
      !value.token
    )
      throw new Error("工坊凭据与地址不匹配");
    return {
      token: value.token as string,
      identity: createHash("sha256")
        .update(value.endpoint + "\0" + value.token)
        .digest("hex"),
    };
  }
  async privateFile(file: string) {
    const stat = await lstat(file);
    if (!stat.isFile() || stat.isSymbolicLink() || stat.mode & 0o077)
      throw new Error("凭据文件必须仅所有者可读");
  }
  media = outputMediaClient(this.request.bind(this), this.content.bind(this));
  async content(
    path: { project_id: string; node_id: string; output_id: string },
    signal: AbortSignal,
    range?: string,
  ) {
    await this.config.ensureService?.();
    const { token } = await this.credentials();
    const parts = [path.project_id, path.node_id, path.output_id].map((value) =>
      encodeURIComponent(value),
    );
    const url = new URL(
      `/v1/visual-workshop/projects/${parts[0]}/nodes/${parts[1]}/outputs/${parts[2]}/content`,
      this.endpoint,
    );
    return fetch(url, {
      headers: {
        Authorization: "Bearer " + token,
        ...(range ? { Range: range } : {}),
      },
      redirect: "error",
      signal,
    });
  }
  async request(
    method: string,
    path: string,
    args: any,
    signal: AbortSignal,
    binary = false,
  ): Promise<any> {
    signal.throwIfAborted();
    await this.config.ensureService?.();
    const { token } = await this.credentials();
    const filled = path.replace(/\{([^}]+)\}/g, (_, key) => {
      const value = args.path?.[key];
      if (
        typeof value !== "string" ||
        !value ||
        value === "." ||
        value === ".."
      )
        throw new Error("缺少或无效路径参数：" + key);
      return encodeURIComponent(value);
    });
    const url = new URL(filled, this.endpoint);
    for (const [key, value] of Object.entries(args.query || {}))
      if (value != null) url.searchParams.set(key, String(value));
    const response = await fetch(url, {
      method,
      redirect: "error",
      signal: AbortSignal.any([signal, AbortSignal.timeout(30000)]),
      headers: {
        Authorization: "Bearer " + token,
        ...(args.body !== undefined
          ? { "Content-Type": "application/json" }
          : {}),
      },
      body: args.body !== undefined ? JSON.stringify(args.body) : undefined,
    });
    if (!response.ok) {
      let problem: any;
      try {
        problem = await response.json();
      } catch {}
      const detail = problem?.detail;
      const error = new Error(
        typeof detail === "string"
          ? detail
          : detail?.message ||
              problem?.message ||
              "工坊请求失败：" + response.status,
      );
      Object.assign(error, {
        code: detail?.code || problem?.code || "FPL_HTTP_" + response.status,
      });
      throw error;
    }
    if (response.status === 204) return binary ? null : { ok: true };
    if (!binary) return response.json();
    if (!(response.headers.get("content-type") || "").startsWith("image/jpeg"))
      throw new Error("工坊未返回受限图片预览");
    const chunks: Uint8Array[] = [];
    let length = 0;
    for await (const chunk of response.body as any) {
      length += chunk.byteLength;
      if (length > 8 * 1024 * 1024) {
        await response.body?.cancel().catch(() => {});
        throw new Error("预览过大");
      }
      chunks.push(chunk);
    }
    return Buffer.concat(chunks);
  }
}
