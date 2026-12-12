// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { AccountAccessProvider } from "../src/platform/auth/AccountAccess";
import { ApiError } from "@fpl/http-errors";
import { ProjectCertification } from "../src/features/accounts/ProjectCertification";

const patch = vi.hoisted(() => vi.fn());
vi.mock("../src/platform/api/client", () => ({
  api: { PATCH: patch },
  unwrap: ({ error }: { error?: Error }) => {
    if (error) throw error;
  },
}));
const permissions = ["projects.certify", "content.write"];
const project = { id: "p", title: "示例", revision: 5, is_official: false };
const queryKey = ["visual", "projects"];
let host: HTMLDivElement;
let root: Root;
let cache: QueryClient;

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("matchMedia", () => ({
    matches: false,
    addEventListener() {},
    removeEventListener() {},
  }));
  patch.mockReset();
  host = document.createElement("div");
  document.body.append(host);
  document.body.style.overflow = "auto";
  root = createRoot(host);
  cache = new QueryClient();
  vi.spyOn(cache, "invalidateQueries");
});
afterEach(() => {
  act(() => root.unmount());
  expect(document.body.style.overflow).toBe("auto");
  document.body.style.overflow = "";
  host.remove();
  vi.unstubAllGlobals();
});

function render(next = project, owner = "a", grants = permissions, listKey = queryKey) {
  act(() =>
    root.render(
      <QueryClientProvider client={cache}>
        <AccountAccessProvider userId={owner} permissions={grants}>
          <ProjectCertification
            kind="visual"
            project={next}
            queryKey={listKey}
          />
        </AccountAccessProvider>
      </QueryClientProvider>,
    ),
  );
}
const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]');
const open = () => act(() => host.querySelector("button")!.click());
const confirm = () =>
  dialog()!.querySelector<HTMLButtonElement>("footer .primary")!;

it("requires both permissions and forgets the open dialog on revocation", () => {
  for (const permission of permissions) {
    render();
    open();
    expect(dialog()).toBeTruthy();
    render(project, "a", [permission]);
    expect(host.querySelector("button")).toBeNull();
    render();
    expect(dialog()).toBeNull();
  }
  expect(patch).not.toHaveBeenCalled();
});

it("locks one submission, retains the error, then refreshes only after explicit retry", async () => {
  let finish!: (value: unknown) => void;
  patch
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        }),
    )
    .mockResolvedValueOnce({});
  render();
  open();
  const button = confirm();
  act(() => {
    button.click();
    button.click();
  });
  expect(patch).toHaveBeenCalledTimes(1);
  expect(patch).toHaveBeenCalledWith(
    "/v1/account/project-certification/{kind}/{project_id}",
    {
      params: { path: { kind: "visual", project_id: "p" } },
      headers: { "X-FPL-Operation-ID": expect.any(String) },
      body: { expected_revision: 5, is_official: true },
    },
  );
  expect(button.disabled).toBe(true);
  act(() => {
    dialog()!.parentElement!.dispatchEvent(
      new MouseEvent("mousedown", { bubbles: true }),
    );
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
  });
  expect(dialog()).toBeTruthy();
  await act(async () => finish({ error: new ApiError("修订冲突", { code: "revision_conflict" }, 409) }));
  expect(dialog()!.querySelector('[role="alert"]')?.textContent).toBe(
    "修订冲突",
  );
  expect(cache.invalidateQueries).not.toHaveBeenCalled();
  await act(async () => button.click());
  expect(patch).toHaveBeenCalledTimes(2);
  expect(patch.mock.calls[1][1].headers).toEqual(patch.mock.calls[0][1].headers);
  expect(dialog()).toBeNull();
  expect(cache.invalidateQueries).toHaveBeenCalledExactlyOnceWith({ queryKey });
});

it.each(["account", "permission", "id", "revision", "official", "unmount"])(
  "ignores late success across %s change and restoration",
  async (change) => {
    let finish!: () => void;
    patch.mockImplementationOnce(() =>
      new Promise<void>((resolve) => {
        finish = () => resolve();
      }).then(() => ({})),
    );
    render();
    open();
    act(() => confirm().click());
    switch (change) {
      case "account":
        render(project, "b");
        break;
      case "permission":
        render(project, "a", []);
        break;
      case "id":
        render({ ...project, id: "b" });
        break;
      case "revision":
        render({ ...project, revision: 6 });
        break;
      case "official":
        render({ ...project, is_official: true });
        break;
      case "unmount":
        act(() => root.render(null));
        break;
    }
    expect(dialog()).toBeNull();
    render();
    open();
    await act(async () => finish());
    expect(confirm().disabled).toBe(false);
    expect(cache.invalidateQueries).not.toHaveBeenCalled();
  },
);

it.each(["transport", "commit"])("refreshes an uncertain %s result without resubmitting or replacing the operation ID", async (failure) => {
  if (failure === "transport") patch.mockRejectedValueOnce(new TypeError("fetch failed"));
  else patch.mockResolvedValueOnce({ error: new ApiError("unknown", { code: "project_certification_commit_unknown" }, 503) });
  patch.mockResolvedValueOnce({});
  render(); open();
  await act(async () => confirm().click());
  expect(cache.invalidateQueries).toHaveBeenCalledExactlyOnceWith({ queryKey });
  expect(patch).toHaveBeenCalledTimes(1);
  expect(dialog()!.querySelector('[role="alert"]')?.textContent).toContain("提交结果未确认");
  const operation = patch.mock.calls[0][1].headers["X-FPL-Operation-ID"];
  await act(async () => confirm().click());
  expect(patch.mock.calls[1][1].headers["X-FPL-Operation-ID"]).toBe(operation);
});

it("resets pending confirmation when the query client changes for the same account and project", async () => {
  let fail!: (cause: Error) => void;
  patch.mockImplementationOnce(
    () =>
      new Promise((_, reject) => {
        fail = reject;
      }),
  );
  const oldCache = cache;
  render();
  open();
  act(() => confirm().click());
  cache = new QueryClient();
  vi.spyOn(cache, "invalidateQueries");
  render();
  expect(dialog()).toBeNull();
  open();
  await act(async () => fail(new TypeError("old response")));
  expect(confirm().disabled).toBe(false);
  expect(dialog()!.querySelector('[role="alert"]')).toBeNull();
  expect(oldCache.invalidateQueries).not.toHaveBeenCalled();
  expect(cache.invalidateQueries).not.toHaveBeenCalled();
});

it.each(["revoke", "revision"])(
  "does not recycle uncertain operations after %s",
  async (change) => {
    patch
      .mockRejectedValueOnce(new TypeError("fetch failed"))
      .mockResolvedValueOnce({});
    render();
    open();
    await act(async () => confirm().click());
    const operation = patch.mock.calls[0][1].headers["X-FPL-Operation-ID"];
    if (change === "revoke") {
      render(project, "a", []);
      render();
    } else {
      render({ ...project, revision: 6 });
    }
    expect(dialog()).toBeNull();
    expect(patch).toHaveBeenCalledTimes(1);
    open();
    await act(async () => confirm().click());
    const request = patch.mock.calls[1][1];
    expect(request.headers["X-FPL-Operation-ID"]).not.toBe(operation);
    expect(request.body.expected_revision).toBe(change === "revision" ? 6 : 5);
  },
);

it("refreshes the originating list when the same project moves to a different list", async () => {
  let finish!: () => void;
  patch.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = () => resolve({});
      }),
  );
  render();
  open();
  act(() => confirm().click());
  render({ ...project }, "a", permissions, ["other-list"]);
  expect(confirm().disabled).toBe(true);
  await act(async () => finish());
  expect(cache.invalidateQueries).toHaveBeenCalledExactlyOnceWith({ queryKey });
  expect(dialog()).toBeNull();
  expect(patch).toHaveBeenCalledTimes(1);
});
