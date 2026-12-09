import { describe, expect, it, vi } from "vitest";
import { GenerationRequestIntent, GenerationRequestScope } from "../src/features/visual-workshop/generation/generationRequest";
import { ApiError } from "../src/platform/api/errors";
const scope = (owner = "owner", service = "http://127.0.0.1:9361") => new GenerationRequestScope(owner, service, "dsh-visual-workshop");
const result = { id: "task", project_id: "project" };
it("distinguishes a pre-intake editor rejection from a lost acknowledgement without retrying", async () => {
  const intent = new GenerationRequestIntent(scope(), "task", "project", {});
  const post = vi.fn().mockRejectedValue(new ApiError("应用正在停止", { code: "application_stopping" }, 409));
  await expect(intent.send(post)).rejects.toThrow("本次生成请求未被接收");
  expect(intent.pending).toBe(false);
  const get = vi.fn();
  await expect(intent.observe(get)).rejects.toThrow("本次生成请求未被接收");
  await expect(intent.send(post)).rejects.toThrow("本次生成请求未被接收");
  expect(post).toHaveBeenCalledTimes(1);
  expect(get).not.toHaveBeenCalled();
});
it("releases a request the server proved was never admitted and keeps the original reason", async () => {
  const intent = new GenerationRequestIntent(scope(), "task", "project", {});
  const post = vi.fn().mockRejectedValue(new ApiError("画布已变化，请刷新后重试", { code: "generation_request_not_admitted" }, 409));
  await expect(intent.send(post)).rejects.toThrow("画布已变化，请刷新后重试");
  expect(intent.pending).toBe(false);
  await expect(intent.observe(vi.fn())).rejects.toThrow("本次生成请求未被接收");
});
it("keeps a proxy error uncertain because the upstream may already have accepted it", async () => {
  const intent = new GenerationRequestIntent(scope(), "task", "project", {});
  await expect(intent.send(vi.fn().mockRejectedValue(new ApiError("更新中", { code: "application_updating" }, 503)))).rejects.toThrow("结果尚未确认");
  expect(intent.pending).toBe(true);
});
it("freezes Source fields and consumes one POST under eight concurrent send calls", async () => {
  const body = { prompt: "original", seed: null, references: ["asset"] };
  const intent = new GenerationRequestIntent(scope(), "task", "project", body);
  body.prompt = "changed"; body.references.push("later");
  const post = vi.fn(async () => result);
  const all = await Promise.all(Array.from({ length: 8 }, () => intent.send(post)));
  expect(post).toHaveBeenCalledExactlyOnceWith({ prompt: "original", seed: null, references: ["asset"] }, intent.requestId);
  expect(all).toHaveLength(8);
  expect(intent.requestId).toMatch(/^[a-f0-9-]{36}$/);
});
it("lost POST acknowledgement retains key and recovers through GET without sending again", async () => {
  const intent = new GenerationRequestIntent(scope(), "task", "project", { prompt: "input" });
  const post = vi.fn().mockRejectedValue(new TypeError("network lost"));
  await expect(intent.send(post)).rejects.toThrow(intent.requestId);
  await expect(intent.send(post)).rejects.toThrow(intent.requestId);
  const get = vi.fn(async () => ({ request_id: intent.requestId, result_kind: "task" as const, state: "active" as const, result }));
  await expect(intent.observe(get)).resolves.toEqual(result);
  await expect(intent.send(post)).resolves.toEqual(result);
  expect(post).toHaveBeenCalledTimes(1); expect(get).toHaveBeenCalledExactlyOnceWith(intent.requestId);
});
describe.each(["preparing", "missing", "wrong-key", "wrong-kind", "wrong-project", "missing-result"])("unknown receipt %s", state => {
  it("never creates another POST or discards the original ID", async () => {
    const intent = new GenerationRequestIntent(scope(), "task", "project", {});
    const post = vi.fn().mockRejectedValue(new Error("lost"));
    await expect(intent.send(post)).rejects.toThrow(intent.requestId);
    const get = vi.fn(async () => {
      if (state === "missing") throw Object.assign(new Error("404"), { status: 404 });
      return { request_id: state === "wrong-key" ? "other" : intent.requestId,
        state: state === "preparing" || state === "aborted" ? state : "active" as const,
        result_kind: state === "wrong-kind" ? "batch" as const : "task" as const,
        result: state === "missing-result" ? undefined : { ...result, project_id: state === "wrong-project" ? "other" : "project" } };
    });
    await expect(intent.observe(get)).rejects.toThrow(intent.requestId);
    await expect(intent.send(post)).rejects.toThrow(intent.requestId);
    expect(post).toHaveBeenCalledTimes(1); expect(intent.pending).toBe(true);
  });
});
it("releases an aborted preparation because no task was admitted or paid", async () => {
  const intent = new GenerationRequestIntent(scope(), "task", "project", {});
  const post = vi.fn().mockRejectedValue(new Error("lost"));
  await expect(intent.send(post)).rejects.toThrow(intent.requestId);
  const get = vi.fn(async () => ({ request_id: intent.requestId, state: "aborted" as const, result_kind: "task" as const }));
  await expect(intent.observe(get)).rejects.toThrow("准备已中止");
  expect(intent.pending).toBe(false);
  await expect(intent.send(post)).rejects.toThrow("准备已中止");
  expect(post).toHaveBeenCalledTimes(1);
});
it("does not cross owner/service/window scope or publish late positive results", async () => {
  let active = true;
  const original = new GenerationRequestScope("owner", "http://service-a", "dsh-visual-workshop", () => active);
  const intent = new GenerationRequestIntent(original, "task", "project", {});
  let finish!: (value: typeof result) => void;
  const post = vi.fn(() => new Promise<typeof result>(resolve => { finish = resolve; }));
  const pending = intent.send(post); await Promise.resolve();
  active = false; finish(result);
  await expect(pending).rejects.toThrow("账号或服务已切换");
  await expect(async () => intent.observe(vi.fn())).rejects.toThrow("账号或服务已切换");
  const next = new GenerationRequestIntent(scope("other", "http://service-b"), "task", "project", {});
  expect(next.requestId).not.toBe(intent.requestId);
  const otherWindow = new GenerationRequestIntent(scope(), "task", "project", {});
  expect(otherWindow.requestId).not.toBe(intent.requestId);
  expect(post).toHaveBeenCalledTimes(1);
});
it("requires an actual account and app scope before any request", () => {
  expect(() => scope("")).toThrow();
  expect(() => new GenerationRequestScope("owner", "service", "other-app")).toThrow();
  const s = scope(); s.revoke();
  expect(() => new GenerationRequestIntent(s, "task", "project", {})).toThrow();
});
