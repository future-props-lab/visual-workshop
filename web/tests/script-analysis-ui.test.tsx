// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";
import { ScriptCardExtraction } from "../src/features/visual-workshop/creative/ScriptCardExtraction";
import ScriptPrevisDraft from "../src/features/visual-workshop/previs/ScriptPrevisDraft";
import type { ScriptSeed } from "../src/features/visual-workshop/creative/api";
const io = vi.hoisted(() => ({
  request: vi.fn(),
  list: vi.fn(),
  create: vi.fn(),
  build: vi.fn(),
  save: vi.fn(),
}));
vi.mock("@platform/api/client", () => ({ fetchApiJson: io.request }));
vi.mock("../src/features/visual-workshop/creative/api", () => ({
  cardsKey: ["cards"],
  createCard: io.create,
  listCards: io.list,
  scriptKey: () => ["script"],
  getScript: async () => ({ episodes: [], revision: 3 }),
}));
vi.mock("../src/features/visual-workshop/previs/api", () => ({
  createPrevis: io.save,
}));
vi.mock("../vendor/toonflow/trumanScene", () => ({
  createSceneDocument: () => ({}),
}));
vi.mock("../vendor/toonflow/trumanHost", () => ({
  mountTrumanMap: () => ({
    buildScript: io.build,
    update: vi.fn(),
    dispose: vi.fn(),
  }),
  scriptSetOptions: () => ({ items: [], suggested: "" }),
}));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
Object.defineProperties(HTMLDialogElement.prototype, {
  showModal: {
    configurable: true,
    value() {
      this.setAttribute("open", "");
    },
  },
  close: {
    configurable: true,
    value() {
      this.removeAttribute("open");
    },
  },
});
const seed = {
  scene: { id: "scene", text: "小林：等等", title: "首场" },
  source: { scene_id: "scene", revision: 3 },
} as ScriptSeed;
const catalog = {
  providers: [
    {
      id: "p",
      enabled: true,
      kind: "openai",
      name: "服务",
      models: [
        {
          id: "m",
          enabled: true,
          slug: "gpt",
          label: "写作",
          capabilities: ["chat"],
        },
      ],
    },
  ],
};
const json = JSON.stringify({
  location: "",
  time: "",
  characters: [{ name: "小林", quote: "小林" }],
  props: [],
  dialogue: [{ speaker: "小林", line: "等等" }],
  actions: [],
});
const task = (body: string) => ({
  request: { ...JSON.parse(body), application_id: "dsh-visual-workshop" },
  id: "task",
  status: "completed",
  text: json,
});
let root: Root, cache: QueryClient;
const reply = (path: string, init: RequestInit) => {
  if (path.endsWith("/model-providers")) return catalog;
  if (path === "/v1/auth/me")
    return {
      user: { id: "owner" },
      permission_keys: ["models.use", "content.write"],
    };
  if (init.method === "POST") return task(String(init.body));
  throw new Error("Unexpected operation: " + path);
};
const tick = () =>
  act(async () => {
    await new Promise((r) => setTimeout(r, 12));
  });
async function show({
  owner = "owner",
  project = "project",
  allow = true,
  writable = true,
  previs = false,
  script = seed,
} = {}) {
  await act(async () =>
    root.render(
      <QueryClientProvider client={cache}>
        <AccountAccessProvider
          userId={owner}
          permissions={
            !writable
              ? ["models.use"]
              : allow
                ? ["models.use", "content.write"]
                : ["content.write"]
          }
        >
          {previs ? (
            <ScriptPrevisDraft
              project={project}
              seed={script}
              onCreated={vi.fn()}
              onCancel={vi.fn()}
              onBusy={vi.fn()}
            />
          ) : (
            <ScriptCardExtraction
              project={project}
              seed={script}
              onClose={vi.fn()}
            />
          )}
        </AccountAccessProvider>
      </QueryClientProvider>,
    ),
  );
  await tick();
}
const btn = (name: string) => {
  const found = Array.from(document.querySelectorAll("button")).find(
    (b) =>
      b.getAttribute("aria-label") === name || b.textContent?.trim() === name,
  );
  expect(found, name).toBeTruthy();
  return found!;
};
async function press(name: string) {
  await act(async () => btn(name).click());
  await tick();
}
async function select() {
  await press("文本模型");
  const choice = document.querySelector<HTMLButtonElement>("[role=option]")!;
  await act(async () => choice.click());
  await tick();
}
const writes = () =>
  io.request.mock.calls.filter(([, init]) => init.method === "POST");
beforeEach(() => {
  sessionStorage.clear();
  io.request.mockReset().mockImplementation(reply);
  io.list.mockReset().mockResolvedValue([]);
  io.create
    .mockReset()
    .mockImplementation(async (_, value) => ({
      ...value,
      id: value.title,
      revision: 0,
    }));
  io.save.mockReset();
  io.build.mockReset().mockResolvedValue({ shots: [], characters: [] });
  root = createRoot(document.body.appendChild(document.createElement("div")));
  cache = new QueryClient({ defaultOptions: { queries: { retry: false } } });
});
afterEach(async () => {
  await act(async () => root.unmount());
  cache.clear();
  document.body.replaceChildren();
  sessionStorage.clear();
});
it("separates catalog errors from empty results and rejects a removed selection", async () => {
  io.request
    .mockRejectedValueOnce(new Error("连接失败"))
    .mockResolvedValueOnce({ providers: [] });
  await show();
  expect(document.body.textContent).toContain("无法读取文本模型目录");
  expect(document.body.textContent).not.toContain("暂无可用文本模型");
  await press("重新读取");
  expect(document.body.textContent).toContain("暂无可用文本模型");
  await act(async () => cache.invalidateQueries());
  await tick();
  await select();
  io.request.mockResolvedValueOnce({ providers: [] });
  await press("提取");
  expect(writes()).toHaveLength(0);
  expect(btn("提取").disabled).toBe(true);
});
it("never replays a lost receipt, checks history explicitly and waits for separate card confirmation", async () => {
  await show();
  await select();
  io.request.mockImplementation((path, init) => {
    if (init.method === "POST") throw new Error("lost");
    return reply(path, init);
  });
  await act(async () => {
    const b = btn("提取");
    b.click();
    b.click();
  });
  await tick();
  expect(writes()).toHaveLength(1);
  expect(io.create).not.toHaveBeenCalled();
  expect(sessionStorage.getItem(sessionStorage.key(0)!)).not.toContain("小林");
  const receipt = task(writes()[0][1].body);
  await show({ project: "other" });
  await show();
  io.request.mockImplementation((path, init) =>
    path === "/v1/core/tasks" ? { items: [receipt] } : reply(path, init),
  );
  await press("核对上次分析");
  expect(writes()).toHaveLength(1);
  expect(io.create).not.toHaveBeenCalled();
  expect(document.body.textContent).toContain("角色卡");
  await press("添加到设定卡");
  expect(io.create).toHaveBeenCalledExactlyOnceWith(
    "project",
    {
      kind: "character",
      title: "小林",
      source: seed.source,
    },
    expect.any(String),
  );
});
it.each(["stop", "account", "project", "permission"])(
  "discards a late paid result on %s",
  async (reason) => {
    let finish!: (value: unknown) => void;
    io.request.mockImplementation((path, init) =>
      init.method === "POST"
        ? new Promise((resolve) => {
            finish = resolve;
          })
        : reply(path, init),
    );
    await show();
    await select();
    await press("提取");
    if (reason === "stop") await press("停止等待");
    else
      await show(
        reason === "account"
          ? { owner: "other" }
          : reason === "project"
            ? { project: "other" }
            : { allow: false },
      );
    const [, init] = writes()[0];
    expect(init.signal.aborted).toBe(true);
    finish(task(init.body));
    await tick();
    expect(io.list).not.toHaveBeenCalled();
    expect(io.create).not.toHaveBeenCalled();
    expect(writes()).toHaveLength(1);
  },
);
it("does not dispatch if the real account changes before submission", async () => {
  await show();
  await select();
  io.request.mockImplementation((path, init) =>
    path === "/v1/auth/me"
      ? { user: { id: "other" }, permission_keys: ["models.use"] }
      : reply(path, init),
  );
  await press("提取");
  expect(writes()).toHaveLength(0);
  expect(document.body.textContent).toContain("账号或模型使用权限已变化");
});
it("keeps rules explicit, local and separate from creating a previs scene", async () => {
  await show({ previs: true, allow: false });
  await press("规则解析");
  expect(io.request).not.toHaveBeenCalled();
  expect(io.build).toHaveBeenCalledWith(seed.scene.text, "");
  expect(io.save).not.toHaveBeenCalled();
  await press("创建白模场景");
  expect(io.save).toHaveBeenCalledTimes(1);
});

it("refuses to populate a changed scene from an earlier pending task and never submits on lookup", async () => {
  await show();
  await select();
  io.request.mockImplementation((path, init) => {
    if (init.method === "POST") throw new Error("lost");
    return reply(path, init);
  });
  await press("提取");
  const receipt = task(writes()[0][1].body);
  io.request.mockImplementation((path, init) =>
    path === "/v1/core/tasks" ? { items: [receipt] } : reply(path, init),
  );
  for (const script of [
    { ...seed, scene: { ...seed.scene, text: "小林：到这里来" } },
    { ...seed, source: { ...seed.source, revision: 4 } },
  ]) {
    await show({ script });
    await press("核对上次分析");
    expect(document.body.textContent).toContain("未找到与当前原文匹配的任务");
    expect(io.list).not.toHaveBeenCalled();
    expect(io.create).not.toHaveBeenCalled();
  }
  await show();
  await press("核对上次分析");
  expect(io.list).toHaveBeenCalledTimes(1);
  expect(writes()).toHaveLength(1);
});
it("never silently switches from a failed AI preview to the local rules", async () => {
  await show({ previs: true });
  await select();
  io.request.mockImplementation((path, init) =>
    init.method === "POST"
      ? { ...task(init.body), status: "failed", error: { message: "模型失败" } }
      : reply(path, init),
  );
  await press("AI 解析");
  expect(document.body.textContent).toContain("模型失败");
  expect(io.build).not.toHaveBeenCalled();
  await press("规则解析");
  expect(io.build).toHaveBeenCalledTimes(1);
  expect(writes()).toHaveLength(1);
  expect(io.save).not.toHaveBeenCalled();
});
it("blocks a paid submission before dispatch when the tab cannot store its request ID", async () => {
  await show();
  await select();
  const stub = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new Error("quota");
  });
  try {
    await press("提取");
    expect(document.body.textContent).toContain("无法记录分析请求编号");
    expect(writes()).toHaveLength(0);
  } finally {
    stub.mockRestore();
  }
});

async function prepareBatch() {
  await show();
  await select();
  io.request.mockImplementation((path, init) => {
    if (init.method !== "POST") return reply(path, init);
    return {
      ...task(init.body),
      text: JSON.stringify({ ...JSON.parse(json), location: "等等" }),
    };
  });
  await press("提取");
  expect(document.querySelectorAll('input[type="checkbox"]')).toHaveLength(2);
}

it("retries only unfinished cards with the same operation and never replays paid extraction", async () => {
  await prepareBatch();
  io.create
    .mockResolvedValueOnce({ id: "first", revision: 0, kind: "character" })
    .mockRejectedValueOnce(new TypeError("lost"));
  const submit = btn("添加到设定卡");
  await act(async () => {
    submit.click();
    submit.click();
  });
  expect(io.create).toHaveBeenCalledTimes(2);
  const [first, second] = io.create.mock.calls;
  expect(first[2]).toBeTruthy();
  expect(second[2]).not.toBe(first[2]);
  const [done, waiting] = document.querySelectorAll<HTMLInputElement>(
    'input[type="checkbox"]',
  );
  expect(done.disabled).toBe(true);
  expect(done.checked).toBe(false);
  expect(waiting.checked).toBe(true);
  expect(document.body.textContent).toContain("未确认");
  await press("添加到设定卡");
  expect(io.create).toHaveBeenCalledTimes(3);
  expect(io.create.mock.calls[2]).toEqual(second);
  expect(writes()).toHaveLength(1);
});

it.each([{ writable: false }, { owner: "b" }, { project: "other" }])(
  "stops the batch without publishing an old receipt after %o",
  async (change) => {
    await prepareBatch();
    let finish!: (value: unknown) => void;
    io.create.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        }),
    );
    await press("添加到设定卡");
    await show(change);
    await show();
    await act(async () =>
      finish({ id: "first", kind: "character", revision: 0 }),
    );
    expect(io.create).toHaveBeenCalledTimes(1);
    expect(cache.getQueryData(["cards"])).toBeUndefined();
    expect(writes()).toHaveLength(1);
  },
);
