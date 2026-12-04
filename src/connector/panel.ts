/** Owner-only panel transport. Workshop mutations continue through native tool approvals. */
import { mkdir, readFile, writeFile, rename } from "node:fs/promises";
import { join } from "node:path";
import { homedir } from "node:os";
import { randomUUID } from "node:crypto";
import { referencePreview } from "./reference-preview.js";
export { referencePreview } from "./reference-preview.js";
export class Preferences {
  constructor(
    readonly directory = join(
      homedir(),
      "Library/Application Support/DSH-FPL-Runtime/connectors/visual-preferences",
    ),
  ) {}
  private tail: Promise<any> = Promise.resolve();
  async read(identity: string) {
    try {
      return JSON.parse(
        await readFile(join(this.directory, identity + ".json"), "utf8"),
      );
    } catch (e: any) {
      if (e.code !== "ENOENT") throw e;
      return { revision: 0, text: "", image: "", video: "" };
    }
  }
  save(identity: string, value: any) {
    const run = this.tail.then(async () => {
      const current = await this.read(identity);
      if (value.revision !== current.revision)
        throw Error("配置已更新，请重新读取后再保存");
      const next = {
        revision: current.revision + 1,
        text: String(value.text || ""),
        image: String(value.image || ""),
        video: String(value.video || ""),
      };
      await mkdir(this.directory, { recursive: true, mode: 0o700 });
      const file = join(this.directory, identity + ".json"),
        tmp = file + "." + randomUUID();
      await writeFile(tmp, JSON.stringify(next), { mode: 0o600 });
      await rename(tmp, file);
      return next;
    });
    this.tail = run.catch(() => {});
    return run;
  }
}
export function installPanelTransport(
  ctx: any,
  client: any,
  preferences: Preferences,
) {
  const registration = ctx.inject(["connection"], (scope: any) =>
    scope.effect(() =>
      scope.connection.fetch.register({
        path: "/api/fpl-workshops",
        methods: ["GET", "POST"],
        requestBody: "buffered",
        async fetch(request: Request) {
          const action = new URL(request.url).searchParams.get("action");
          try {
            let identity: string;
            try {
              identity = (await client.credentials()).identity;
            } catch {
              if (action === "status" && request.method === "GET")
                return Response.json({
                  connected: false,
                  connectionError: "未配置连接。请在视觉工坊中授权 DSH 连接。",
                  projects: [],
                  models: [],
                });
              throw Error("请先配置视觉工坊连接");
            }
            if (action === "reference-preview" && request.method === "POST") {
              const body = (await request.json()) as any;
              const data = await referencePreview(
                client,
                body.target,
                request.signal,
              );
              return new Response(data ?? null, {
                status: data ? 200 : 204,
                headers: {
                  "Content-Type": "image/jpeg",
                  "Cache-Control": "private, no-store",
                  "X-Content-Type-Options": "nosniff",
                },
              });
            }
            if (
              action?.startsWith("interaction-") &&
              request.method === "POST"
            ) {
              const body = (await request.json()) as any;
              const base = "/v1/visual-workshop/interaction";
              if (action === "interaction-create")
                return Response.json(
                  await client.request(
                    "POST",
                    base,
                    { body: { kind: body.kind, project_id: body.project_id } },
                    request.signal,
                  ),
                );
              if (
                typeof body.id !== "string" ||
                !/^[a-f0-9-]{36}$/.test(body.id)
              )
                throw Error("无效的应用请求");
              if (action === "interaction-status")
                return Response.json(
                  await client.request(
                    "GET",
                    base + "/requests/" + body.id,
                    {},
                    request.signal,
                  ),
                );
              if (action === "interaction-cancel")
                return Response.json(
                  await client.request(
                    "POST",
                    base + "/requests/" + body.id + "/cancel",
                    { body: {} },
                    request.signal,
                  ),
                );
              throw Error("不支持的应用操作");
            }
            if (action === "preferences" && request.method === "POST") {
              const value = (await request.json()) as any;
              const options = await client.request(
                "GET",
                "/v1/visual-workshop/generation-options",
                {},
                request.signal,
              );
              for (const kind of ["image", "video"])
                if (
                  value[kind] &&
                  !options.models.some(
                    (m: any) => m.id === value[kind] && m.kind === kind,
                  )
                )
                  throw Error("模型已不可用或能力不匹配");
              if (value.text)
                throw Error(
                  "应用尚未提供文本配置接口，请使用 DSH 当前会话模型",
                );
              return Response.json(await preferences.save(identity, value));
            }
            if (action !== "status" || request.method !== "GET")
              return Response.json({ error: "不支持的操作" }, { status: 400 });
            const prefs = await preferences.read(identity);
            try {
              const [projects, options] = await Promise.all([
                client.request(
                  "GET",
                  "/v1/visual-workshop/projects",
                  {},
                  request.signal,
                ),
                client.request(
                  "GET",
                  "/v1/visual-workshop/generation-options",
                  {},
                  request.signal,
                ),
              ]);
              return Response.json(
                {
                  connected: true,
                  endpoint: client.endpoint.origin,
                  projects,
                  models: options.models,
                  preferences: prefs,
                },
                { headers: { "Cache-Control": "no-store" } },
              );
            } catch {
              return Response.json({
                connected: false,
                connectionError: "工坊暂不可达，请确认应用正在运行",
                projects: [],
                models: [],
                preferences: prefs,
              });
            }
          } catch (e: any) {
            return Response.json({ error: e.message }, { status: 409 });
          }
        },
      }),
    ),
  );
  ctx.effect(() => () => registration.dispose());
}
