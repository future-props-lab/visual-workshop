import { Preferences, installPanelTransport } from "./panel.js";
import { installMedia } from "./media.js";
import { MutationApprovals } from "./approvals.js";
import Schema from "@deepseek-ai/schemastery";
import AjvModule from "ajv/dist/2020.js";
import { hostSchema } from "./schema.js";
import { readFileSync } from "node:fs";
import { WorkshopClient, type Config as Options } from "./client.js";
import { Bindings } from "./bindings.js";
export const name = "dsh-visual-workshop";
const metadata = JSON.parse(
  readFileSync(new URL("../../package.json", import.meta.url), "utf8"),
);
export const inject = ["tools", "attachments"];
export const Config = Schema.object({
  endpoint: Schema.string().description(
    "本地工坊地址；留空使用连接设置或 9360",
  ),
  credentialFile: Schema.string().description(
    "工坊 plugin.json；留空使用统一存储登记",
  ),
  connectionFile: Schema.string().description("本地连接设置文件；通常留空"),
  bindingDirectory:
    Schema.string().description("会话项目绑定保存目录；通常留空"),
});
const specs = JSON.parse(
  readFileSync(new URL("./tools.json", import.meta.url), "utf8"),
);
const object = (properties: any, required: string[] = []) => ({
  type: "object",
  properties,
  required,
  additionalProperties: false,
});
const id = { type: "string", minLength: 1 };
const previewPath =
  "/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs/{output_id}/preview";
export function apply(ctx: any, options: Options = {}) {
  // Reject duplicate activation before installing media, approval, or panel transports.
  const client = new WorkshopClient(options),
    bindings = new Bindings(options.bindingDirectory);
  for (const spec of specs)
    if (ctx.tools.get(spec.name))
      throw new Error("检测到已有视觉工坊工具，请先停用旧连接器：" + spec.name);
  installMedia(ctx, client, bindings);
  const preferences = new Preferences(
    options.bindingDirectory
      ? options.bindingDirectory + "/preferences"
      : undefined,
  );
  installPanelTransport(ctx, client, preferences);
  const approvals = new MutationApprovals(
    ctx,
    client,
    bindings,
    specs.find((s: any) => s.name === "fpl_visual_get_canvas").outputSchema,
  );
  const Ajv = (AjvModule as any).default || AjvModule;
  const ajv = new Ajv({ strict: false, validateFormats: false });
  const localSpecs = [
    {
      name: "fpl_visual_bind_project",
      title: "绑定视觉项目",
      inputSchema: object({ project_id: id, node_id: id }, ["project_id"]),
    },
    {
      name: "fpl_visual_binding",
      title: "读取当前项目与任务",
      inputSchema: object({}),
    },
    {
      name: "fpl_visual_preview_output",
      title: "展示图片或视频候选",
      inputSchema: object({ node_id: id, output_id: id }, [
        "node_id",
        "output_id",
      ]),
    },
    {
      name: "fpl_visual_preferences",
      title: "读取视觉工坊执行偏好",
      inputSchema: object({}),
    },
  ];
  for (const spec of [...specs, ...localSpecs])
    if (ctx.tools.get(spec.name))
      throw new Error("检测到已有视觉工坊工具，请先停用旧连接器：" + spec.name);
  const register = (spec: any, run: (args: any, exec: any) => Promise<any>) => {
    const validate = ajv.compile(spec.inputSchema);
    const validateOutput = spec.outputSchema
      ? ajv.compile(spec.outputSchema)
      : undefined;
    ctx.effect(() =>
      ctx.tools.register({
        name: spec.name,
        description: spec.description || spec.title,
        parameters: hostSchema(spec.inputSchema),
        output: {
          schema: hostSchema(spec.outputSchema || {}),
          render: (_args: any, value: any) => [
            { type: "text", text: JSON.stringify(value) },
            ...(value.visual_workshop?.items || [])
              .filter((item: any) => item.attachment)
              .map((item: any) => ({
                type: "image",
                attachment: item.attachment,
              })),
          ],
          presentationMeta: (_args: any, value: any) => ({
            title: spec.title,
            ...(value.preview_attachment
              ? { preview_attachment: value.preview_attachment }
              : {}),
            ...(value.visual_workshop
              ? { visual_workshop: value.visual_workshop }
              : {}),
          }),
        },
        presentCall: () => ({
          card: "generic",
          title: spec.title,
          kind: spec.method === "GET" ? "read" : "execute",
        }),
        presentResult: (_args: any, result: any) => ({
          card: "generic",
          title: spec.title,
          content: result.meta?.preview_attachment
            ? [{ type: "image", attachment: result.meta.preview_attachment }]
            : undefined,
        }),
        async execute(args: any, exec: any) {
          exec.signal.throwIfAborted();
          if (
            spec.name === "fpl_visual_generate" &&
            !args.body?.model_id &&
            args.body?.kind
          ) {
            const { identity } = await client.credentials();
            const pref = await preferences.read(identity);
            if (pref[args.body.kind])
              args = {
                ...args,
                body: { ...args.body, model_id: pref[args.body.kind] },
              };
          }
          if (!validate(args))
            throw new Error(
              "参数不符合工坊接口：" + ajv.errorsText(validate.errors),
            );
          const execute = async (approved: any) => {
            const value = await run(approved, exec);
            if (
              validateOutput &&
              !validateOutput(
                Object.fromEntries(
                  Object.entries(value).filter(
                    ([key]) =>
                      ![
                        "visual_workshop",
                        "preview_attachment",
                        "open_url",
                      ].includes(key),
                  ),
                ),
              )
            )
              throw new Error("工坊返回值不符合公开契约");
            return value;
          };
          return spec.method &&
            !["GET", "HEAD", "OPTIONS"].includes(spec.method)
            ? approvals.run(spec, args, exec, execute)
            : execute(args);
        },
      }),
    );
  };
  async function context(exec: any) {
    const session = String(
      exec.agent?.sessionId || exec.agent?.session?.id || exec.agent?.id || "",
    );
    const { identity } = await client.credentials();
    const binding = await bindings.get(session, identity);
    return { session, identity, binding };
  }
  async function bound(exec: any) {
    const value = await context(exec);
    if (!value.binding)
      throw new Error("请先使用 fpl_visual_bind_project 绑定项目");
    await client.request(
      "GET",
      "/v1/visual-workshop/projects/{project_id}",
      { path: { project_id: value.binding.project_id } },
      exec.signal,
    );
    return { ...value, binding: value.binding };
  }
  for (const spec of specs)
    register(spec, async (args, exec) => {
      const state =
        spec.name === "fpl_visual_list_projects" ||
        spec.name === "fpl_visual_create_project" ||
        spec.name === "fpl_visual_generation_options"
          ? undefined
          : await bound(exec);
      if (state) {
        if (
          args.path?.project_id &&
          args.path.project_id !== state.binding.project_id
        )
          throw new Error("项目与当前会话绑定不符");
        if (
          spec.name.endsWith("task_status") ||
          spec.name.endsWith("cancel_task")
        ) {
          const task = await client.request(
            "GET",
            "/v1/visual-workshop/generation-tasks/{task_id}",
            args,
            exec.signal,
          );
          if (task.project_id !== state.binding.project_id)
            throw new Error("任务不属于当前项目");
        }
      }
      const result = await client.request(
        spec.method,
        spec.path,
        args,
        exec.signal,
      );
      if (state && spec.name === "fpl_visual_generate") {
        await bindings.record(
          state.session,
          state.identity,
          state.binding.project_id,
          "tasks",
          result.id,
        );
      }
      if (
        state &&
        spec.name === "fpl_visual_task_status" &&
        result.status === "completed" &&
        result.canvas_node_id
      ) {
        const path = {
          project_id: state.binding.project_id,
          node_id: result.canvas_node_id,
        };
        const outputs = await client.request(
          "GET",
          "/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs",
          { path },
          exec.signal,
        );
        const output = outputs.items.find(
          (item: any) => item.generation_task_id === result.id,
        );
        if (
          output &&
          !(state.binding.displayed_outputs || []).includes(output.id)
        ) {
          const shown = await display(
            { ...path, output_id: output.id },
            exec.signal,
          );
          if (!shown.visual_workshop.items[0].error)
            await bindings.record(
              state.session,
              state.identity,
              state.binding.project_id,
              "displayed_outputs",
              output.id,
            );
          return { ...result, ...shown };
        }
      }
      if (state && spec.name === "fpl_visual_get_output")
        return { ...result, ...(await display(args.path, exec.signal)) };
      if (state && spec.name === "fpl_visual_list_outputs") {
        const items = await Promise.all(
          (result.items || [])
            .slice(0, 4)
            .map((item: any) =>
              display({ ...args.path, output_id: item.id }, exec.signal),
            ),
        );
        return {
          ...result,
          visual_workshop: {
            title: "候选输出",
            items: items.flatMap((item) => item.visual_workshop.items),
            remaining: Math.max(0, result.items.length - 4),
            more: result.items
              .slice(4)
              .map((item: any) => ({
                ...args.path,
                output_id: item.id,
                kind: item.kind,
                open_url: new URL(
                  "/apps/visual-workshop/projects/" +
                    encodeURIComponent(args.path.project_id) +
                    "/canvas",
                  client.endpoint,
                ).href,
              })),
          },
        };
      }
      return result;
    });
  register(localSpecs[0], async (args, exec) => {
    const state = await context(exec);
    await client.request(
      "GET",
      "/v1/visual-workshop/projects/{project_id}",
      { path: args },
      exec.signal,
    );
    if (args.node_id) {
      const canvas = await client.request(
        "GET",
        "/v1/visual-workshop/projects/{project_id}/canvas",
        { path: args },
        exec.signal,
      );
      if (!canvas.nodes.some((n: any) => n.id === args.node_id))
        throw new Error("绑定节点不存在");
    }
    const binding = {
      ...args,
      tasks:
        state.binding?.project_id === args.project_id
          ? state.binding!.tasks
          : [],
    };
    return await bindings.set(state.session, state.identity, binding);
  });
  register(localSpecs[1], async (_args, exec) => (await bound(exec)).binding);
  register(localSpecs[2], async (args, exec) => {
    const { binding } = await bound(exec);
    const path = { project_id: binding.project_id, ...args };
    return { ...path, ...(await display(path, exec.signal)) };
  });
  async function display(path: any, signal: AbortSignal) {
    const open_url = new URL(
      "/apps/visual-workshop/projects/" +
        encodeURIComponent(path.project_id) +
        "/canvas",
      client.endpoint,
    ).href;
    const item: any = { ...path, open_url };
    try {
      const info = await client.media.describe(path, signal);
      item.kind = info.kind;
      try {
        const data = await client.media.preview(path, signal);
        item.attachment = await ctx.attachments.saveImage({
          data,
          mediaType: "image/jpeg",
          name: path.output_id + ".jpg",
        });
      } catch (error: any) {
        if (signal.aborted) throw error;
        item.preview_error = error.message;
      }
    } catch (error: any) {
      if (signal.aborted) throw error;
      item.error = error.message;
    }
    return {
      preview_attachment: item.attachment,
      visual_workshop: { title: "输出预览", items: [item] },
      open_url,
    };
  }

  register(localSpecs[3], async () => {
    const { identity } = await client.credentials();
    return preferences.read(identity);
  });

  if (options.registerApplication !== false) {
    const dashboard = ctx.inject(["dshCore"], (scope: any) =>
      scope.effect(() =>
        scope.dshCore.registerApplication({
          id: "visual-workshop",
          name: "视觉创作工坊",
          tools: [],
          dashboard: {
            category: "visual",
            description: "FPL 工坊插件的视觉创作适配器",
            package_name: metadata.name,
            version: metadata.version,
            icon: "image",
            url: new URL("/apps/visual-workshop", client.endpoint).href,
          },
        }),
      ),
    );
    ctx.effect(() => () => dashboard.dispose());
  }
  if (options.registerSkill !== false) {
    const skill = ctx.inject(["skills"], (scope: any) =>
      scope.effect(() =>
        scope.skills.register({
          name: "fpl-visual-workshop",
          description: "连接工坊、生成图片、查看候选并写回画布",
          source: "bundled",
          provider: name,
          content: readFileSync(
            new URL("./workflow.md", import.meta.url),
            "utf8",
          ),
        }),
      ),
    );
    ctx.effect(() => () => skill.dispose());
  }
}
