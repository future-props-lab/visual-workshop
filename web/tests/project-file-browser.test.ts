// @vitest-environment jsdom
import { expect, it, vi } from "vitest";
import { fileBrowser } from "@platform/fileBrowser";

const request = vi.hoisted(() => vi.fn());
vi.mock("@platform/api/client", () => ({ requestApi: request }));

it("only targets the active project's original files from the shared browser", async () => {
  const original = {
    id: "original",
    project_id: "p",
    source: "project",
    is_reference: false,
    reference_id: null,
    revision: 6,
  };
  const link = {
    ...original,
    id: "shared",
    source: "library",
    is_reference: true,
    reference_id: "r",
  };
  const rows = [
    original,
    link,
    { ...link, id: "missing", reference_id: null },
    { ...link, id: "contradiction", is_reference: false },
    { ...original, id: "other", project_id: "q" },
    { ...original, id: "unknown", revision: null },
  ];
  request.mockImplementation(async (path: string, init: RequestInit) => {
    if (init.method === "DELETE" || init.method === "PATCH")
      return new Response(null, { status: 204 });
    return Response.json({
      items: path.startsWith("/v1/file-folders") ? [] : rows,
    });
  });
  const { items } = await fileBrowser.browse({ projectId: "p" });
  expect(items).toHaveLength(rows.length);
  expect(items[0]).toMatchObject({ canRename: true, canRemove: true });
  for (const item of items.slice(1)) {
    expect(item).toMatchObject({ canRename: false, canRemove: false });
    await expect(fileBrowser.rename!(item, "renamed")).rejects.toThrow();
    await expect(fileBrowser.remove!(item)).rejects.toThrow();
  }
  expect(request).toHaveBeenCalledTimes(2);
  await fileBrowser.rename!(items[0], "new name");
  expect(request.mock.calls[2][0]).toBe("/v1/files/original");
  expect(JSON.parse(request.mock.calls[2][1].body)).toEqual({
    display_name: "new name",
    expected_revision: 6,
  });
  await fileBrowser.remove!(items[0]);
  expect(request.mock.calls[3][0]).toBe(
    "/v1/files/original?expected_revision=6",
  );
});
