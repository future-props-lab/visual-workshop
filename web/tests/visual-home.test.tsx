// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { projectHomeKey } from "@fpl/project-library/management";
import { visualWorkshopQueryKeys } from "../src/features/visual-workshop/queryKeys";
import VisualWorkshopHome from "../src/features/visual-workshop/home/VisualWorkshopHome";
import { useAccountId } from "../src/platform/auth/AccountAccess";

const api = vi.hoisted(() => ({
  list: vi.fn(),
  create: vi.fn(),
  patch: vi.fn(),
}));
vi.mock("../src/features/visual-workshop/api", () => ({
  getVisualWorkshopProjects: api.list,
  createVisualWorkshopProject: api.create,
  patchVisualWorkshopProject: api.patch,
}));
vi.mock("../src/shared/ui/project-library/cards", () => ({
  ProjectCoverPreview: () => <span data-preview-owner={useAccountId()} />,
}));
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let root: Root;
let host: HTMLDivElement;
let client: QueryClient;
beforeEach(() => {
  vi.clearAllMocks();
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
});
afterEach(() => {
  act(() => root.unmount());
  client.clear();
  host.remove();
});
async function mount(writable = true) {
  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <VisualWorkshopHome
          account={{
            id: "owner-fixture",
            permissions: writable ? ["content.write"] : [],
          }}
          navigateCore={vi.fn()}
          mascot={<span data-mascot="original" />}
        />
      </QueryClientProvider>,
    );
  });
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 30));
  });
}
const project = (id: string, updated_at: string) => ({
  id,
  title: id,
  updated_at,
  revision: 1,
  kind: "canvas",
  status: "draft",
  created_at: updated_at,
  is_official: false,
});
it("shows the newest three real projects and bridges the owner context for previews", async () => {
  api.list.mockResolvedValue({
    items: [
      project("old", "2026-01-01"),
      project("middle", "2026-02-02"),
      project("newest", "2026-04-04"),
      project("third", "2026-03-03"),
    ],
  });
  await mount();
  expect([...host.querySelectorAll("h3")].map((e) => e.textContent)).toEqual([
    "newest",
    "third",
    "middle",
  ]);
  expect(
    host.querySelectorAll('[data-preview-owner="owner-fixture"]'),
  ).toHaveLength(3);
  expect(host.querySelectorAll('[data-mascot="original"]')).toHaveLength(1);
  expect(
    host.querySelector('a[href="/apps/visual-workshop/card-library"]'),
  ).not.toBeNull();
  expect(
    host.querySelector('a[href="/apps/visual-workshop/tasks"]'),
  ).not.toBeNull();
});
it("keeps the brand composition in an empty readonly account and hides write actions", async () => {
  api.list.mockResolvedValue({ items: [] });
  await mount(false);
  expect(host.textContent).toContain("你的第一个世界，从这里开始");
  expect(host.textContent).not.toContain("新建项目");
  expect(host.querySelector(".visual-home__collage")).not.toBeNull();
  expect(host.querySelector('[data-mascot="original"]')).not.toBeNull();
});
it("prevents duplicate creates while pending and offers the error without navigating", async () => {
  api.list.mockResolvedValue({ items: [] });
  let reject!: (error: Error) => void;
  api.create.mockImplementation(
    () =>
      new Promise((_resolve, fail) => {
        reject = fail;
      }),
  );
  await mount();
  const button = host.querySelector<HTMLButtonElement>(
    ".visual-home__primary",
  )!;
  await act(async () => {
    button.click();
  });
  expect(button.disabled).toBe(true);
  await act(async () => {
    button.click();
  });
  expect(api.create).toHaveBeenCalledTimes(1);
  await act(async () => {
    reject(Object.assign(new Error("fixture create error"), { status: 422 }));
  });
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 20));
  });
  expect(host.querySelector('[role="alert"]')?.textContent).toContain(
    "fixture create error",
  );
  expect(button.disabled).toBe(false);
});
it("shows retry on project loading failure while retaining the hero", async () => {
  api.list.mockRejectedValue(new Error("fixture offline"));
  await mount();
  expect(host.textContent).toContain("项目暂时无法读取");
  expect(host.textContent).not.toContain("你的第一个世界");
  api.list.mockResolvedValue({ items: [project("recovered", "2026-11-27")] });
  await act(async () => {
    [...host.querySelectorAll("button")]
      .find((e) => e.textContent === "重新加载")!
      .click();
  });
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 20));
  });
  expect(host.textContent).toContain("recovered");
});
it("does not offer renaming to readonly users with existing projects", async () => {
  api.list.mockResolvedValue({ items: [project("readonly", "2026-11-27")] });
  await mount(false);
  expect(host.textContent).not.toContain("新建项目");
  const trigger = host.querySelector<HTMLButtonElement>(".visual-home__more")!;
  await act(async () => {
    trigger.dispatchEvent(
      new KeyboardEvent("keydown", { key: "Enter", bubbles: true }),
    );
  });
  expect(document.body.textContent).not.toContain("重命名");
  expect(document.body.textContent).toContain("打开画布");
});
async function submitRename() {
  await mount();
  const trigger = host.querySelector<HTMLButtonElement>(".visual-home__more")!;
  await act(async () => {
    trigger.dispatchEvent(
      new KeyboardEvent("keydown", { key: "Enter", bubbles: true }),
    );
  });
  const menuRename = [
    ...document.querySelectorAll<HTMLElement>('[role="menuitem"]'),
  ].find((e) => e.textContent === "重命名")!;
  await act(async () => {
    menuRename.click();
  });
  const input = document.querySelector<HTMLInputElement>(
    '[role="dialog"] input',
  )!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(
      HTMLInputElement.prototype,
      "value",
    )!.set!.call(input, "unsaved new title");
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await act(async () => {
    document
      .querySelector("form")!
      .dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
  });
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 20));
  });
  return { trigger, input };
}

it("preserves the rename draft on revision conflict and cancel never submits", async () => {
  api.list.mockResolvedValue({ items: [project("conflict", "2026-11-27")] });
  const { ApiError } = await import("../src/platform/api/client");
  api.patch.mockRejectedValue(
    new ApiError("revision conflict", { code: "revision_conflict" }, 409),
  );
  const { trigger, input } = await submitRename();
  expect(
    document.querySelector('[role="dialog"] [role="alert"]')?.textContent,
  ).toContain("项目已在其他页面更新");
  expect(input.value).toBe("unsaved new title");
  expect(api.patch.mock.calls[0][0]).toMatchObject({ revision: 1 });
  const count = api.patch.mock.calls.length;
  await act(async () => {
    [...document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button')]
      .find((e) => e.textContent === "取消")!
      .click();
  });
  expect(api.patch).toHaveBeenCalledTimes(count);
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 20));
  });
  expect(document.activeElement).toBe(trigger);
});

it.each(["advance", "remove", "revoke"])(
  "does not let a late rename undo a list change or a permission change (%s)",
  async (change) => {
    const original = project("scene", "2026-12-10");
    const key = projectHomeKey(
      visualWorkshopQueryKeys.projects,
      "owner-fixture",
    );
    api.list.mockResolvedValue({ items: [original] });
    let complete!: () => void;
    api.patch.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          complete = () => resolve({ ...original, title: "late", revision: 2 });
        }),
    );
    await submitRename();
    expect(api.patch).toHaveBeenCalledTimes(1);
    const expected = {
      items:
        change === "remove"
          ? []
          : [
              change === "advance"
                ? { ...original, title: "newest", revision: 3 }
                : original,
            ],
    };
    if (change === "revoke") {
      await mount(false);
      await mount(true);
    } else {
      await act(async () => {
        client.setQueryData(key, expected);
      });
    }
    await act(async () => complete());
    expect(client.getQueryData(key)).toEqual(expected);
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    expect(host.textContent).not.toContain("late");
  },
);

it.each([
  { id: "other", revision: 2 },
  { id: "scene", revision: 1 },
  { id: "scene" },
])("keeps the draft on an invalid rename receipt %j", async (response) => {
  api.list.mockResolvedValue({ items: [project("scene", "2026-12-10")] });
  api.patch.mockResolvedValueOnce(response);
  const { input } = await submitRename();
  expect(
    document.querySelector('[role="dialog"] [role="alert"]')?.textContent,
  ).toContain("改名回执与当前项目不符");
  expect(input.value).toBe("unsaved new title");
  expect(host.querySelector("h3")?.textContent).toBe("scene");
});
