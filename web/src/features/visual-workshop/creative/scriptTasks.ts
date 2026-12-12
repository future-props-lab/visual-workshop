import { z } from "zod";
import { fetchApiJson } from "@platform/api/client";
import { APPLICATION_ID } from "@platform/api/studioAuth";
import { scriptPrompt } from "./scriptAnalysis";

const tasks = "/v1/core/tasks";
const id = z.string().min(1);
const catalog = z.object({
  providers: z.array(
    z.object({
      id,
      name: z.string(),
      enabled: z.boolean(),
      kind: z.string(),
      models: z.array(
        z.object({
          id,
          slug: id,
          label: z.string(),
          enabled: z.boolean(),
          capabilities: z.array(z.string()),
        }),
      ),
    }),
  ),
});

export async function getTextModels(signal: AbortSignal) {
  const data = catalog.safeParse(
    await fetchApiJson("/v1/core/model-providers", { signal }),
  );
  if (!data.success) throw new Error("模型目录格式无效");
  return data.data.providers.flatMap((provider) => {
    if (
      !provider.enabled ||
      !["openai", "openai_responses", "deepseek"].includes(provider.kind)
    )
      return [];
    return provider.models
      .filter((m) => m.enabled && m.capabilities.includes("chat"))
      .map((m) => ({
        value: JSON.stringify([provider.id, provider.kind, m.id, m.slug]),
        label: provider.name + " · " + (m.label || m.slug),
        connection: provider.id,
        slug: m.slug,
        responses: provider.kind === "openai_responses",
      }));
  });
}
type Model = Awaited<ReturnType<typeof getTextModels>>[number];
type Task = {
  id: string;
  status: string;
  text: string;
  error?: { message: string };
  request: {
    request_id: string;
    session_id: string;
    application_id: string;
    kind: string;
    capability: string;
    connection_id: string;
    model: string;
    messages: { role: string; content: string }[];
  };
};

function wait(signal: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    const abort = () => {
      clearTimeout(timer);
      reject(signal.reason);
    };
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", abort);
      resolve();
    }, 900);
    signal.addEventListener("abort", abort, { once: true });
  });
}

// A model is supplied only by a new, explicit submission. Checking a lost
// receipt is read-only, even when Core has not seen the request yet.
export async function runAnalysisTask(
  context: { project: string; revision?: number },
  source: string,
  requestId: string,
  signal: AbortSignal,
  model?: Model,
) {
  signal.throwIfAborted();
  const sessionId =
    "script:" + context.project + ":" + (context.revision ?? "paste");
  let task: Task | undefined;
  if (model) {
    task = await fetchApiJson<Task>(tasks, {
      method: "POST",
      signal,
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        request_id: requestId,
        session_id: sessionId,
        kind: "model",
        capability: "chat",
        connection_id: model.connection,
        model: model.slug,
        messages: [
          { role: "system", content: scriptPrompt },
          { role: "user", content: source },
        ],
        parameters: {
          temperature: 0,
          [model.responses ? "max_output_tokens" : "max_tokens"]: 5000,
        },
      }),
    });
  } else {
    const history = await fetchApiJson<{ items: Task[] }>(tasks, { signal });
    task = history.items.find((item) => item.request?.request_id === requestId);
  }
  const taskId = task?.id;
  for (let poll = 0; ; poll++) {
    signal.throwIfAborted();
    const req = task?.request;
    if (
      !task ||
      !taskId ||
      task.id !== taskId ||
      req?.request_id !== requestId ||
      req.application_id !== APPLICATION_ID ||
      req.session_id !== sessionId ||
      req.kind !== "model" ||
      req.capability !== "chat" ||
      (model &&
        (req.connection_id !== model.connection || req.model !== model.slug)) ||
      req.messages?.length !== 2 ||
      req.messages[0].role !== "system" ||
      req.messages[0].content !== scriptPrompt ||
      req.messages[1].role !== "user" ||
      req.messages[1].content !== source
    )
      throw new Error("未找到与当前原文匹配的任务");
    switch (task.status) {
      case "completed":
        return { status: task.status, text: task.text };
      case "failed":
      case "cancelled":
        return { status: task.status, error: task.error?.message };
      case "running":
      case "queued":
      case "processing":
        break;
      default:
        throw new Error("任务尚未确认完成，请检查模型任务记录");
    }
    if (poll >= 120) throw new Error("等待分析结果超时");
    await wait(signal);
    signal.throwIfAborted();
    task = await fetchApiJson<Task>(tasks + "/" + encodeURIComponent(taskId), {
      signal,
    });
  }
}

export async function verifyScriptAccount(owner: string, signal: AbortSignal) {
  const me = await fetchApiJson<{
    user: { id: string };
    permission_keys?: string[];
  }>("/v1/auth/me", { signal });
  if (me.user.id !== owner || !me.permission_keys?.includes("models.use"))
    throw new Error("账号或模型使用权限已变化，请重新打开当前项目。");
}
