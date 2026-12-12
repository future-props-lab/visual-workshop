import { expect, it, vi } from "vitest";
import {
  getTextModels,
  runAnalysisTask,
} from "../src/features/visual-workshop/creative/scriptTasks";
import {
  analyzeWithRules,
  parseAnalysis,
  scriptPrompt,
} from "../src/features/visual-workshop/creative/scriptAnalysis";
const request = vi.hoisted(() => vi.fn());
vi.mock("@platform/api/client", () => ({ fetchApiJson: request }));
const source = "内景 夜\n小林：等等";
const signal = new AbortController().signal;
const model = {
  id: "a",
  slug: "gpt",
  enabled: true,
  capabilities: ["chat"],
  label: "分析",
};
const provider = {
  id: "p",
  name: "服务",
  kind: "openai",
  enabled: true,
  models: [model],
};
const json = JSON.stringify({
  location: "内景",
  time: "夜",
  characters: [
    { name: "小林", quote: "小林" },
    { name: "小李", quote: "小李" },
  ],
  dialogue: [],
  props: [],
  actions: [],
});
it("uses only enabled standard chat options and keeps the analysis grounded in the input", async () => {
  request.mockResolvedValueOnce({
    providers: [
      provider,
      { ...provider, enabled: false },
      { ...provider, kind: "a2a" },
      {
        ...provider,
        models: [
          { ...model, enabled: false },
          { ...model, capabilities: ["vision"] },
        ],
      },
    ],
  });
  const options = await getTextModels(signal);
  expect(options).toHaveLength(1);
  expect(request).toHaveBeenCalledWith("/v1/core/model-providers", { signal });
  expect(parseAnalysis(source, json).characters).toEqual([
    { name: "小林", quote: "小林" },
  ]);
  expect(() => parseAnalysis(source, "{}")).toThrow("格式无效");
  expect(analyzeWithRules(source).dialogue).toEqual([
    { speaker: "小林", line: "等等" },
  ]);
});

const match = {
  application_id: "dsh-visual-workshop",
  request_id: "uid",
  session_id: "script:project:3",
  connection_id: "p",
  kind: "model",
  model: "gpt",
  capability: "chat",
  messages: [
    { role: "system", content: scriptPrompt },
    { role: "user", content: source },
  ],
};
const completed = {
  id: "a:b",
  request: match,
  status: "completed",
  text: json,
};
it.each(["openai", "deepseek", "openai_responses"])(
  "submits exactly one %s task and reads a matching completed receipt",
  async (kind) => {
    request
      .mockReset()
      .mockResolvedValueOnce({ providers: [{ ...provider, kind }] })
      .mockResolvedValueOnce({
        ...completed,
        status: "queued",
        text: "partial",
      })
      .mockResolvedValueOnce(completed);
    const [option] = await getTextModels(signal);
    vi.useFakeTimers();
    try {
      const promise = runAnalysisTask(
        { project: "project", revision: 3 },
        source,
        "uid",
        signal,
        option,
      );
      await vi.advanceTimersByTimeAsync(901);
      await expect(promise).resolves.toEqual({
        status: "completed",
        text: json,
      });
      const [path, init] = request.mock.calls[1];
      expect(path).toBe("/v1/core/tasks");
      expect(init.method).toBe("POST");
      expect(JSON.parse(init.body)).toMatchObject({
        connection_id: "p",
        model: "gpt",
        kind: "model",
        capability: "chat",
        request_id: "uid",
        messages: [
          {
            role: "system",
            content: expect.stringContaining("只返回 JSON 对象"),
          },
          { role: "user", content: source },
        ],
        parameters: {
          temperature: 0,
          [kind === "openai_responses" ? "max_output_tokens" : "max_tokens"]:
            5000,
        },
      });
      expect(request).toHaveBeenNthCalledWith(3, "/v1/core/tasks/a%3Ab", {
        signal,
      });
      expect(request).toHaveBeenCalledTimes(3);
    } finally {
      vi.useRealTimers();
    }
  },
);
it.each([
  { application_id: "another" },
  { session_id: "script:another" },
  { request_id: "other" },
  {
    messages: [
      { role: "system", content: scriptPrompt },
      { role: "user", content: "different" },
    ],
  },
  { session_id: "script:project:4" },
])("does not accept history for a different context: %j", async (fields) => {
  request
    .mockReset()
    .mockResolvedValueOnce({
      items: [{ ...completed, request: { ...match, ...fields } }],
    });
  await expect(
    runAnalysisTask({ project: "project", revision: 3 }, source, "uid", signal),
  ).rejects.toThrow("匹配");
  expect(request).toHaveBeenCalledExactlyOnceWith("/v1/core/tasks", { signal });
});
it("stops polling on abort without resubmitting or consuming partial text", async () => {
  const controller = new AbortController();
  request
    .mockReset()
    .mockResolvedValueOnce({
      items: [{ ...completed, status: "running", text: "partial" }],
    });
  const promise = runAnalysisTask(
    { project: "project", revision: 3 },
    source,
    "uid",
    controller.signal,
  );
  await Promise.resolve();
  controller.abort();
  await expect(promise).rejects.toMatchObject({ name: "AbortError" });
  expect(request).toHaveBeenCalledTimes(1);
});
