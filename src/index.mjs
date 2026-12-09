import { connectionOptions } from "../lib/visual/client.js";
import { apply as installVisualConnector } from "../lib/visual/index.js";
/** DSH lifecycle adapter. The independent application owns its own process and data. */
import Schema from "@deepseek-ai/schemastery";
import { readFileSync } from "node:fs";
import { applicationRequest } from "./client.mjs";
const operations = JSON.parse(
  readFileSync(new URL("./operations.json", import.meta.url), "utf8"),
);
const nativeTools = JSON.parse(readFileSync(new URL("./native-tools.json", import.meta.url), "utf8"));
export const inject = ["dshCore", "tools", "attachments"];
export const name = "dsh-visual-workshop";
export const Config = Schema.object({
  bindingDirectory: Schema.string().description("视觉项目绑定存储目录；留空沿用既有绑定"),
  connectionFile: Schema.string().description("既有视觉连接设置；通常留空"),
  manageService: Schema.boolean()
    .default(false)
    .description("连接已启动的应用；高级启停须明确选择本应用的运行程序和数据"),
  goExecutable: Schema.string().description('高级：明确选择已安装 Go 应用可执行文件'),
  goDataRoot: Schema.string().description('对应的既有 Go 数据根；启动不初始化或迁移'),
  goWebRoot: Schema.string().description('可选的 Go 页面构建目录'),
  serviceDirectory: Schema.string().description(
    "独立服务安装目录；留空使用本机安装包登记",
  ),
  endpoint: Schema.string()
    .description("独立工坊服务地址"),
  credentialFile: Schema.string().description(
    "应用初始化生成的 plugin.json 路径",
  ),
});
export const apply = (ctx, config = {}) => {
  config = connectionOptions(config);
  const endpoint = new URL(config.endpoint || "http://127.0.0.1:9361");
  if (
    endpoint.protocol !== "http:" ||
    endpoint.hostname !== "127.0.0.1" ||
    endpoint.username ||
    endpoint.password ||
    endpoint.search ||
    endpoint.hash ||
    endpoint.pathname !== "/"
  )
    throw new Error("应用连接必须是本机独立服务地址。");
  return (async function* () {
    const service = ctx.dshCore.manageLocalService?.({
            id: "dsh-visual-workshop",
            endpoint: endpoint.href,
            installation: new URL(
              "./service-installation.json",
              import.meta.url,
            ),
            serviceDirectory: config.serviceDirectory,
            nativeGo: config.goExecutable || config.goDataRoot || config.goWebRoot ? {
              executable:config.goExecutable || '', dataRoot:config.goDataRoot || '', webRoot:config.goWebRoot,
            } : undefined,
            manageService: config.manageService,
            keepRunningOnDispose: true,
            manifest: new URL("./runtime/service.json", import.meta.url),
          });
    if (config.manageService === true && !service)
      throw new Error("自动启停需要 dsh-fpl-core 0.5，请先更新 Core 插件");
    if (config.manageService === true && (config.goExecutable || config.goDataRoot || config.goWebRoot) && typeof service?.nativeStatus !== 'function') {
      await service?.dispose?.();
      throw new Error('当前 Core 连接器未提供 Go 原生启停合同，请更新 Core 插件。');
    }
    yield async () => {
      if (service?.dispose) await service.dispose();
      // Disconnection never owns the lifetime of the application process.
    };
    // Activation only registers capabilities. The first business request owns startup.
    config = {...config, ensureService: () => service?.start(),
      credentialFileProvider: async () => (await ctx.dshCore.localServiceConfiguration?.("dsh-visual-workshop"))?.credentialFile};
    const enhanced = Boolean(ctx.tools && ctx.attachments);
    const enhancedTools = enhanced ? JSON.parse(readFileSync(new URL("../lib/visual/tools.json", import.meta.url), "utf8")) : [];
    const enhancedNames = new Set([...enhancedTools.map(tool => tool.name),"fpl_visual_bind_project","fpl_visual_binding","fpl_visual_preview_output","fpl_visual_preferences"]);
    if (enhanced) installVisualConnector(ctx, {...config, registerApplication:false, registerSkill:false});
    const removeNative = ctx.dshCore.registerNativeTools?.(ctx, nativeTools.filter(tool => !enhanced || !enhancedNames.has(tool.name)),
      (operation, args, execution) => applicationRequest(ctx, config, endpoint, "visual-workshop", operation, args, execution));
    yield () => removeNative?.();
    const skillScope = ctx.inject(["skills"], scope => {
      scope.effect(() => scope.skills.register({
        name: "fpl-visual-workshop", description: "视觉创作工坊的读取、编辑、任务与资源交接流程。",
        source: "bundled", provider: name,
        content: readFileSync(new URL("./workflow.md", import.meta.url), "utf8") + (enhanced ? "\n\n" + readFileSync(new URL("../lib/visual/workflow.md", import.meta.url), "utf8") : ""),
      }));
    });
    yield () => skillScope.dispose();
    let disposed = false,
      unregister,
      state;
    const tools = [
      {
        name: "list_projects",
        description: "列出 视觉创作工坊 的项目。",
        inputSchema: {
          type: "object",
          properties: {},
          additionalProperties: false,
        },
        execute: async (_arguments, context) =>
          applicationRequest(
            ctx,
            config,
            endpoint,
            "visual-workshop",
            { method: "GET", path: "/v1/visual-workshop/projects" },
            {},
            context,
          ),
      },
      {
        name: "list_operations",
        description:
          "查看此应用的公开操作及路径参数；修改前先读取当前项目版本。",
        inputSchema: {
          type: "object",
          properties: {},
          additionalProperties: false,
        },
        execute: async () =>
          operations.map(({ operation_id, method, path }) => ({
            operation_id,
            method,
            path,
          })),
      },
      {
        name: "request",
        description:
          "调用应用的公开操作。保持原接口的版本校验与请求 ID；files 将 Core 资源 ID 作为上传文件传入。导出的文件保存为 Core 资源。",
        inputSchema: {
          type: "object",
          properties: {
            operation_id: {
              type: "string",
              enum: operations.map((o) => o.operation_id),
            },
            path: { type: "object", additionalProperties: { type: "string" } },
            query: { type: "object" },
            body: {},
            files: { type: "object", additionalProperties: { type: "string" } },
          },
          required: ["operation_id"],
          additionalProperties: false,
        },
        execute: async (arguments_, context) => {
          const operation = operations.find(
            (o) => o.operation_id === arguments_.operation_id,
          );
          if (!operation) throw new Error("应用操作未登记。");
          return applicationRequest(
            ctx,
            config,
            endpoint,
            "visual-workshop",
            operation,
            arguments_,
            context,
          );
        },
      },
    ];
    const register = (ready) => {
      if (disposed || state === ready) return;
      unregister?.();
      unregister = ctx.dshCore.registerApplication({
        id: "visual-workshop",
        name: "视觉创作工坊",
        tools,
        dashboard: {
          category: "visual",
          description: "统一管理图像、视频与自由画布项目。",
          capabilities: ["图像", "视频", "画布", "设定库"],
          package_name: "@dsh-plugin-fpl/dsh-visual-workshop",
          version: "0.3.0",
          icon: "image",
          ...(ready
            ? {
                url: new URL("/apps/visual-workshop", endpoint).href,
                icon_url: new URL("/app-icon.svg", endpoint).href,
              }
            : {}),
        },
      });
      state = ready;
    };
    const probe = async () => {
      try {
        const response = await fetch(new URL("/ready", endpoint), {
          signal: AbortSignal.timeout(2000),
          redirect: "error",
        });
        const result = response.ok ? await response.json() : null;
        register(
          result?.status === "ready" &&
            result?.application === "dsh-visual-workshop",
        );
      } catch {
        register(false);
      }
    };
    register(false);
    void probe();
    const timer = setInterval(() => void probe(), 5000);
    yield () => {
      disposed = true;
      clearInterval(timer);
      unregister?.();
    };
  })();
};
