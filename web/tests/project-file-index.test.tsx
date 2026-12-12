// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { fileQueries } from "@features/files/fileQueries";
import { fileQueryKeys, invalidateFileScope } from "@features/files/queryKeys";
import { useProjectFileIndex } from "@features/files/useProjectFileIndex";

const read = vi.hoisted(() => vi.fn());
vi.mock("@platform/api/client", async (original) => ({
  ...(await original<object>()),
  api: { GET: read },
  unwrap: (value: unknown) => value,
}));

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let client: QueryClient;
let root: Root;
let index: ReturnType<typeof useProjectFileIndex>;

beforeEach(() => {
  read.mockReset();
  root = createRoot(document.createElement("div"));
  client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  });
});
afterEach(() => {
  act(() => root.unmount());
  client.clear();
});

function Probe({ project, enabled }: { project: string; enabled: boolean }) {
  index = useProjectFileIndex(project, { mediaKind: "image", enabled });
  return null;
}
function mount(project = "p", count = 1, enabled = true) {
  act(() =>
    root.render(
      <QueryClientProvider client={client}>
        {Array.from({ length: count }, (_, k) => (
          <Probe key={k} project={project} enabled={enabled} />
        ))}
      </QueryClientProvider>,
    ),
  );
}
async function until(predicate: () => boolean) {
  for (let i = 0; i < 100 && !predicate(); i++) {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 5));
    });
  }
  expect(predicate()).toBe(true);
}

it("uses the same scoped filters for the key and the real request, leaving reference-free pages separate", async () => {
  const options = {
    projectId: "p",
    folderId: "f",
    query: "分镜",
    mediaKind: "image",
    sort: "name",
    includeReferences: false,
  } as const;
  read.mockResolvedValue({ items: [] });
  await client.fetchQuery(fileQueries.list(options));
  const [path, init] = read.mock.calls[0];
  expect(path).toBe("/v1/files");
  expect(init.signal.aborted).toBe(false);
  expect(init.params.query).toEqual({
    project_id: "p",
    folder_id: "f",
    query: "分镜",
    media_kind: "image",
    sort: "name",
    include_references: false,
    include_svg: true,
  });
  expect(client.getQueryData(fileQueryKeys.list(options))).toEqual({
    items: [],
  });
  expect(
    client.getQueryData(
      fileQueryKeys.list({ ...options, includeReferences: true }),
    ),
  ).toBeUndefined();
  expect(fileQueryKeys.list({ projectId: "p" })).toEqual(
    fileQueryKeys.list({ projectId: "p", includeReferences: true }),
  );
});

it("keeps a partial index non-authoritative until every current folder refreshes", async () => {
  let failed = true;
  read.mockImplementation(async (path, { params: { query } }) => {
    if (path === "/v1/file-folders") return { items: [{ id: "f" }] };
    if (query.folder_id === "f" && failed) throw Error("offline");
    return { items: [{ id: query.folder_id ?? "root" }] };
  });
  mount();
  await until(() => index.failed && index.byId.has("root"));
  expect(index.ready).toBe(false);
  failed = false;
  await act(async () => {
    index.refetch();
  });
  await until(() => index.ready);
  expect([...index.byId.keys()]).toEqual(["root", "f"]);
  const refresh = Promise.withResolvers<{ items: never[] }>();
  read.mockImplementationOnce(() => refresh.promise);
  await act(async () => {
    void invalidateFileScope(client, "p");
  });
  await until(() => !index.ready);
  expect(index.byId.has("root")).toBe(true);
  await act(async () => refresh.resolve({ items: [] }));
  await until(() => index.ready);
  expect([...index.byId.keys()]).toEqual(["f"]);
});

it("does not read for a hidden diff and cancels a request only after its last observer leaves", async () => {
  read.mockImplementation(() => new Promise(() => {}));
  mount("p", 1, false);
  expect(read).not.toHaveBeenCalled();
  mount("p", 2);
  expect(read).toHaveBeenCalledTimes(1);
  const [path, { signal }] = read.mock.calls[0];
  expect(path).toBe("/v1/file-folders");
  mount("p");
  expect(signal.aborted).toBe(false);
  mount("q");
  expect(signal.aborted).toBe(true);
  expect(read.mock.calls[1][1].params.query).toEqual({ project_id: "q" });
  expect(index.ready).toBe(false);
});
