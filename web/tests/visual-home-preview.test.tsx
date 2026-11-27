// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import VisualWorkshopHome from "../src/features/visual-workshop/home/VisualWorkshopHome";

const fixture = vi.hoisted(() => ({ list: vi.fn(), blob: vi.fn() }));
vi.mock("../src/features/visual-workshop/api", () => ({
  getVisualWorkshopProjects: fixture.list,
  createVisualWorkshopProject: vi.fn(),
  patchVisualWorkshopProject: vi.fn(),
}));
vi.mock("../src/platform/api/client", async (importOriginal) => ({
  ...(await importOriginal<object>()),
  fetchApiBlob: fixture.blob,
}));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root, host: HTMLDivElement, client: QueryClient;
beforeEach(() => {
  vi.clearAllMocks();
  vi.stubGlobal("IntersectionObserver", undefined);
  URL.createObjectURL = vi.fn(() => "blob:isolated-home-preview");
  URL.revokeObjectURL = vi.fn();
  fixture.list.mockResolvedValue({
    items: [
      {
        id: "preview-project",
        title: "真实接口预览",
        revision: 1,
        updated_at: "2026-11-27",
        preview: {
          kind: "image",
          version: "1",
          urls: ["/v1/files/preview-fixture/thumbnail"],
        },
      },
    ],
  });
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
});
afterEach(() => {
  act(() => root.unmount());
  client.clear();
  host.remove();
  vi.unstubAllGlobals();
});
async function mount() {
  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <VisualWorkshopHome
          account={{ id: "preview-owner", permissions: [] }}
          mascot={null}
          navigateCore={vi.fn()}
        />
      </QueryClientProvider>,
    );
  });
  for (let i = 0; i < 3; i++)
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
}
it("loads the production preview component through the authenticated product client", async () => {
  fixture.blob.mockResolvedValue(
    new Blob(["isolated image fixture"], { type: "image/png" }),
  );
  await mount();
  expect(fixture.blob).toHaveBeenCalledWith(
    "/v1/files/preview-fixture/thumbnail",
    expect.objectContaining({ signal: expect.any(AbortSignal) }),
  );
  expect(
    host
      .querySelector('img[alt="真实接口预览的项目预览"]')
      ?.getAttribute("src"),
  ).toBe("blob:isolated-home-preview");
  expect(
    client
      .getQueryCache()
      .find({
        queryKey: [
          "project-card-preview",
          "preview-owner",
          "canvas",
          "preview-project",
          "1",
        ],
      }),
  ).toBeDefined();
});
it("keeps project navigation when its preview cannot be read", async () => {
  fixture.blob.mockRejectedValue(new Error("fixture missing preview"));
  await mount();
  expect(
    host.querySelector('button[aria-label="打开 真实接口预览"]'),
  ).not.toBeNull();
  expect(host.textContent).toContain("暂无内容预览");
  expect(
    host.querySelector(
      'a[href="/apps/visual-workshop/projects/preview-project/canvas"]',
    ),
  ).not.toBeNull();
});
