// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterAll, afterEach, beforeEach, expect, it, vi } from "vitest";
import { AccountAccessProvider } from "@platform/auth/AccountAccess";
import { cardsKey, type Card } from "@features/visual-workshop/creative/api";
import { useProjectCardCreation } from "@features/visual-workshop/creative/useProjectCardCreation";
import { useCardCreation } from "@features/visual-workshop/creative/useCardCreation";

vi.hoisted(() => vi.stubEnv("VITE_API_BASE", "https://visual.invalid"));
const send = vi.fn<typeof fetch>();
const open = vi.fn();
const attach = vi.fn<(card: Card) => Promise<void>>();
const card: Card = {
  id: "result",
  revision: 1,
  kind: "character",
  title: "新建角色",
  design: "",
  archived: false,
};
const parent: Card = {
  ...card,
  id: "source",
  title: "星野",
  adopted_asset_id: "image",
  source: { scene_id: "scene", revision: 2 },
};
let root: Root;
let cache: QueryClient;
let creation: ReturnType<typeof useCardCreation>;

function Host({ project, readOnly }: { project: string; readOnly: boolean }) {
  creation = useCardCreation("character", "角色", open, attach, {
    project,
    readOnly,
  });
  return null;
}
function render(owner = "a", project = "p", writable = true, readOnly = false) {
  act(() =>
    root.render(
      <QueryClientProvider client={cache}>
        <AccountAccessProvider
          userId={owner}
          permissions={writable ? ["content.write"] : ["models.use"]}
        >
          <Host project={project} readOnly={readOnly} />
        </AccountAccessProvider>
      </QueryClientProvider>,
    ),
  );
}
function operation(index: number, project?: string) {
  const request = send.mock.calls[index][0];
  if (!(request instanceof Request)) throw Error("missing request");
  expect(request.url).toBe(
    `https://visual.invalid/v1/visual-workshop${project ? "/projects/" + project : ""}/asset-cards`,
  );
  expect(request.method).toBe("POST");
  const id = request.headers.get("X-FPL-Operation-ID");
  expect(id).toBeTruthy();
  return id;
}

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("fetch", send.mockReset());
  attach.mockReset().mockResolvedValue(undefined);
  open.mockReset();
  cache = new QueryClient();
  root = createRoot(document.createElement("div"));
});
afterEach(() => {
  act(() => root.unmount());
  cache.clear();
  vi.unstubAllGlobals();
});
afterAll(() => vi.unstubAllEnvs());

it.each(["network", "commit", "missing receipt"])(
  "keeps the operation for a manual retry after %s failure, then starts a new card",
  async (failure) => {
    render();
    if (failure === "network")
      send.mockRejectedValueOnce(new TypeError("fetch failed"));
    else if (failure === "missing receipt")
      send.mockResolvedValueOnce(new Response(null, { status: 204 }));
    else
      send.mockResolvedValueOnce(
        Response.json({ code: "commit_unknown" }, { status: 503 }),
      );
    send
      .mockResolvedValueOnce(Response.json(card))
      .mockResolvedValueOnce(Response.json({ ...card, id: "next" }));
    await act(async () => {
      await Promise.all([creation.add(), creation.add()]);
    });
    expect(send).toHaveBeenCalledTimes(1);
    expect(creation.error).toContain("未确认");
    expect(open).not.toHaveBeenCalled();
    expect(cache.getQueryData(cardsKey)).toBeUndefined();
    const first = operation(0);
    const refreshed = { ...card, revision: 2, title: "已更新" };
    cache.setQueryData(cardsKey, [refreshed]);
    await act(() => creation.add());
    expect(operation(1)).toBe(first);
    expect(cache.getQueryData(cardsKey)).toEqual([refreshed]);
    expect(open).toHaveBeenCalledExactlyOnceWith(card.id);
    await act(() => creation.add());
    expect(operation(2)).not.toBe(first);
    expect(
      cache.getQueryData<Card[]>(cardsKey)?.map((item) => item.id),
    ).toEqual(["result", "next"]);
  },
);

it("separates variants by the actual request body", async () => {
  render();
  send
    .mockRejectedValueOnce(new Error("lost"))
    .mockResolvedValueOnce(Response.json(card));
  await act(() => creation.add(parent));
  await act(() => creation.add({ ...parent, adopted_asset_id: "replacement" }));
  expect(operation(0)).not.toBe(operation(1));
  const request = send.mock.calls[1][0];
  if (!(request instanceof Request)) throw Error("missing request");
  expect(await request.json()).toMatchObject({
    parent_id: parent.id,
    parent_asset_id: "replacement",
    source: parent.source,
    title: "星野 · 变体",
  });
});

it("retries only the failed attachment, once even on two immediate clicks", async () => {
  render();
  send.mockResolvedValueOnce(Response.json(card));
  attach.mockRejectedValueOnce(new Error("附加失败"));
  await act(() => creation.add());
  expect(creation.canRetry).toBe(true);
  const retry = creation.retry;
  await act(async () => {
    await Promise.all([retry(), retry()]);
  });
  await act(() => retry());
  expect(send).toHaveBeenCalledTimes(1);
  expect(attach).toHaveBeenCalledTimes(2);
  expect(creation.canRetry).toBe(false);
  expect(creation.error).toBe("");
});

it.each(["account", "project", "permission", "read-only", "unmount"])(
  "drops late receipts and stale actions on %s change and restoration",
  async (change) => {
    render();
    let finish!: (response: Response) => void;
    send.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        }),
    );
    const original = creation;
    let pending!: Promise<void>;
    act(() => {
      pending = original.add();
    });
    await vi.waitFor(() => expect(send).toHaveBeenCalledTimes(1));
    if (change === "account") render("b");
    else if (change === "project") render("a", "other");
    else if (change === "permission") render("a", "p", false);
    else if (change === "read-only") render("a", "p", true, true);
    else act(() => root.render(null));
    render();
    await act(async () => {
      finish(Response.json(card));
      await pending;
    });
    await act(() => original.add());
    expect(send).toHaveBeenCalledTimes(1);
    expect(cache.getQueryData(cardsKey)).toBeUndefined();
    expect(open).not.toHaveBeenCalled();
    expect(attach).not.toHaveBeenCalled();
    expect(creation.busy).toBe(false);
    expect(creation.error).toBe("");
  },
);

it("does not offer another owner a late failed attachment", async () => {
  render();
  send.mockResolvedValueOnce(Response.json(card));
  let reject!: (error: Error) => void;
  attach.mockImplementationOnce(
    () =>
      new Promise((_, fail) => {
        reject = fail;
      }),
  );
  let pending!: Promise<void>;
  act(() => {
    pending = creation.add();
  });
  await vi.waitFor(() => expect(attach).toHaveBeenCalledTimes(1));
  render("b");
  await act(async () => {
    reject(new Error("private"));
    await pending;
  });
  await act(() => creation.retry());
  expect(attach).toHaveBeenCalledTimes(1);
  expect(creation.canRetry).toBe(false);
  expect(creation.error).toBe("");
});

it("rejects creation without an account, content.write, or in a read-only project", async () => {
  render("");
  await act(() => creation.add());
  render("a", "p", false);
  await act(() => creation.add());
  render("a", "p", true, true);
  await act(() => creation.add());
  expect(send).not.toHaveBeenCalled();
});

it("distinguishes a definite rejection from an uncertain receipt", async () => {
  render();
  send
    .mockResolvedValueOnce(
      Response.json({ detail: "参考图无效" }, { status: 422 }),
    )
    .mockResolvedValueOnce(Response.json(card));
  await act(() => creation.add(parent));
  expect(creation.error).toBe("参考图无效");
  expect(cache.getQueryData(cardsKey)).toBeUndefined();
  await act(() => creation.add(parent));
  expect(operation(0)).not.toBe(operation(1));
});

it("keeps independent unknown operations and recognizes the same variant after a refetch", async () => {
  render();
  send
    .mockRejectedValueOnce(new TypeError("lost"))
    .mockResolvedValueOnce(Response.json({ ...card, id: "other" }))
    .mockResolvedValueOnce(Response.json(card));
  await act(() => creation.add(parent));
  await act(() => creation.add());
  await act(() =>
    creation.add({ ...parent, source: { revision: 2, scene_id: "scene" } }),
  );
  expect(operation(1)).not.toBe(operation(0));
  expect(operation(2)).toBe(operation(0));
});

function projectHost() {
  type Project = Parameters<typeof useProjectCardCreation>[0];
  const report = vi.fn();
  const replace = vi
    .fn<Project["replaceProjectCardIds"]>()
    .mockResolvedValue(undefined);
  const canvas: ReturnType<Project["readCanvas"]> = {
    revision: 1,
    conflict: false,
    projectCardIds: ["existing"],
    nodes: [],
    groups: [],
    edges: [],
  };
  let actions!: ReturnType<typeof useProjectCardCreation>;
  function ProjectHost({ project }: { project: string }) {
    actions = useProjectCardCreation(
      {
        projectId: project,
        readCanvas: () => canvas,
        canvasReady: true,
        conflict: undefined,
        replaceProjectCardIds: replace,
      },
      report,
      open,
    );
    return null;
  }
  function show(project = "p") {
    act(() =>
      root.render(
        <QueryClientProvider client={cache}>
          <AccountAccessProvider userId="a" permissions={["content.write"]}>
            <ProjectHost project={project} />
          </AccountAccessProvider>
        </QueryClientProvider>,
      ),
    );
  }
  show();
  return {
    report,
    replace,
    canvas,
    show,
    get add() {
      return actions.add;
    },
  };
}

it("retries only project attachment after a failed optimistic save, then allows a new card", async () => {
  const project = projectHost();
  send
    .mockRejectedValueOnce(new TypeError("network"))
    .mockResolvedValueOnce(Response.json(card))
    .mockResolvedValueOnce(Response.json({ ...card, id: "other" }));
  project.replace.mockImplementationOnce(async (ids) => {
    project.canvas.projectCardIds = ids;
    throw new Error("版本冲突");
  });
  await act(async () => {
    await Promise.all([project.add("character"), project.add("character")]);
  });
  expect(send).toHaveBeenCalledTimes(1);
  await act(() => project.add("character"));
  expect(operation(0, "p")).toBe(operation(1, "p"));
  expect(project.report).toHaveBeenLastCalledWith(
    expect.stringContaining("版本冲突"),
  );
  expect(open).not.toHaveBeenCalled();
  await act(() => project.add("character"));
  expect(send).toHaveBeenCalledTimes(2);
  expect(project.replace.mock.calls.map(([ids]) => ids)).toEqual([
    ["existing", card.id],
    ["existing", card.id],
  ]);
  expect(open).toHaveBeenCalledExactlyOnceWith(card);
  await act(() => project.add("character"));
  expect(operation(2, "p")).not.toBe(operation(0, "p"));
});

it("drops late project creation before attaching across a project switch", async () => {
  const project = projectHost();
  let finish!: (value: Response) => void;
  send.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  let work!: Promise<void>;
  act(() => {
    work = project.add("character");
  });
  await vi.waitFor(() => expect(send).toHaveBeenCalledTimes(1));
  project.show("other");
  project.show();
  await act(async () => {
    finish(Response.json(card));
    await work;
  });
  expect(cache.getQueryData(cardsKey)).toBeUndefined();
  expect(project.replace).not.toHaveBeenCalled();
  expect(open).not.toHaveBeenCalled();
});

it("keeps identical reference images on different nodes separate and refuses to attach after a source replacement", async () => {
  const project = projectHost();
  const node = {
    kind: "image" as const,
    asset_id: "A",
    id: "first",
    title: "林",
    position: { x: 0, y: 0 },
  };
  const second = { ...node, id: "second" };
  project.canvas.nodes = [node, second];
  send
    .mockRejectedValueOnce(new Error("lost"))
    .mockImplementationOnce(async () => {
      project.canvas.nodes = [node, { ...second, asset_id: "B" }];
      return Response.json(card);
    })
    .mockResolvedValueOnce(Response.json({ ...card, id: "other" }));
  await act(() => project.add("character", node));
  await act(() => project.add("character", second));
  expect(operation(0, "p")).not.toBe(operation(1, "p"));
  expect(project.replace).not.toHaveBeenCalled();
  expect(project.report).toHaveBeenLastCalledWith(
    expect.stringContaining("原素材已更改"),
  );
  project.canvas.nodes = [{ ...node, position: { x: 5, y: 3 } }];
  await act(() => project.add("character", node));
  expect(operation(2, "p")).toBe(operation(0, "p"));
  expect(project.replace).toHaveBeenCalledExactlyOnceWith(
    ["existing", "other"],
    { nodeId: node.id, cardId: "other" },
  );
  expect(open).not.toHaveBeenCalled();
});
