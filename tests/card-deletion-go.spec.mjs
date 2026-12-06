import { createRequire } from "node:module";
import { readFile, writeFile, mkdir } from "node:fs/promises";
import { execFile } from "node:child_process";
import { promisify } from "node:util";
import { fileURLToPath } from "node:url";
import { resolve } from "node:path";
import { createHash } from "node:crypto";
const repo = fileURLToPath(new URL("../", import.meta.url)), { test, expect } = createRequire(resolve(repo, "web/package.json"))("@playwright/test"), execute = promisify(execFile), sha = (x) => createHash("sha256").update(x).digest("hex"), base = "/v1/visual-workshop/asset-cards";
async function close(page, origin) {
  if (!page.url().startsWith(origin + "/")) return;
  await page.evaluate(async () => {
    const r = await fetch("/v1/auth/me");
    if (!r.ok) return;
    const me = await r.json(), q = { scope: JSON.stringify(["dsh-visual-workshop", me.user.id]), pending: [] };
    window.dispatchEvent(new CustomEvent("fpl:close-editor-session", { detail: q }));
    if (!q.pending.length) throw Error("Missing save handler");
    await Promise.all(q.pending);
  });
  await page.goto("about:blank");
  await page.waitForLoadState("networkidle");
}
async function identity(api, origin) {
  const me = await api.get(origin + "/v1/auth/me");
  if (me.ok()) return (await me.json()).user.id;
  const entry = await api.get(origin + "/__desktop/entry"), state = new URL(entry.url()).searchParams.get("state");
  expect(state).toBeTruthy();
  expect((await api.post(origin + "/v1/app/local-session", { headers: { Origin: origin }, data: { state } })).status()).toBe(200);
  return (await (await api.get(origin + "/v1/auth/me")).json()).user.id;
}
async function headers(context, origin) {
  const csrf = (await context.cookies(origin)).find((c) => c.name.endsWith("_csrf") && c.name !== "core_csrf");
  expect(csrf).toBeTruthy();
  return { Origin: origin, "X-CSRF-Token": csrf.value };
}
async function enter(page, origin) {
  await page.goto(origin + "/__desktop/entry");
  await page.getByRole("button", { name: "\u672C\u5730\u8FDB\u5165", exact: true }).click();
  await expect(page.getByRole("heading", { name: "\u6211\u7684\u521B\u4F5C\u9879\u76EE", exact: true })).toBeVisible();
  await page.goto(origin + "/apps/visual-workshop/card-library");
  await expect(page.getByRole("heading", { name: "\u8BBE\u5B9A\u5E93", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "\u65B0\u5EFA\u89D2\u8272\u5361", exact: true })).toBeEnabled();
}
async function archived(page) {
  await page.getByRole("combobox", { name: "\u5361\u7247\u5F52\u6863\u72B6\u6001", exact: true }).click();
  await page.getByRole("option", { name: "\u5DF2\u5F52\u6863", exact: true }).click();
}
test("complete Go card deletion preserves originals, detaches typed references, reparents variants and recovers a lost response", async ({ page, context }, info) => {
  info.annotations.push({ type: "twp", description: "card-deletion.complete-go" });
  const c = JSON.parse(await readFile(resolve(repo, ".runtime/card-deletion-verification/current.json"), "utf8")), source = JSON.parse(await readFile(resolve(repo, ".runtime/local-source.json"), "utf8")), directory = resolve(repo, ".local/card-deletion-browser", Date.now() + "-" + process.pid);
  await mkdir(directory, { recursive: true, mode: 448 });
  const root = resolve(directory, "visual"), origin = "http://127.0.0.1:18592", binary = resolve(c.path, "bin/fpl-visual"), helper = resolve(c.path, "bin/card-deletion-fixture"), manifest = resolve(directory, "runtime.json");
  await writeFile(manifest, JSON.stringify({ ...source, version: 2, visual_binary: binary, visual_root: root, visual_port: 18592, web_root: c.webRoot }), { mode: 384 });
  const cli = async (action) => JSON.parse((await execute(process.execPath, [resolve(repo, "scripts/application.mjs"), action, "--runtime", manifest], { cwd: repo, timeout: 12e4, maxBuffer: 2 << 20 })).stdout), get = async (path) => {
    const r = await context.request.get(origin + path);
    expect(r.status(), path).toBe(200);
    return r.json();
  }, post = async (path, data) => context.request.post(origin + path, { headers: await headers(context, origin), data }), content = async (card) => {
    const r = await context.request.get(origin + "/v1/files/" + card.asset + "/content");
    expect(r.status()).toBe(200);
    expect(sha(await r.body())).toBe(card.sha256);
  };
  const report = { core: c.coreRevision, visual: c.visualRevision, binarySHA256: sha(await readFile(binary)), fixtureSHA256: c.fixtureSourceSHA256, webTreeSHA256: c.webTreeSHA256, modelsCalled: 0, pageErrors: [], externalRequests: [], checks: [] };
  page.on("pageerror", (e) => report.pageErrors.push(e.message));
  page.on("request", (r) => {
    const u = new URL(r.url());
    if (!["127.0.0.1", "localhost"].includes(u.hostname) && ["http:", "https:"].includes(u.protocol)) report.externalRequests.push(u.origin);
    if (r.method() === "POST" && /generation-batches|image-generations|video-generations|audio-generations/.test(u.pathname)) report.modelsCalled++;
  });
  let active = false, fixture, owner;
  const receipts = [];
  const remove = async (key) => {
    await page.getByRole("button", { name: "\u5F7B\u5E95\u5220\u9664" + fixture.cards[key].title, exact: true }).click();
    const d = page.getByRole("dialog", { name: "\u5F7B\u5E95\u5220\u9664\u8BBE\u5B9A\u5361", exact: true });
    await expect(d).toBeVisible();
    await expect(d.getByText("\u6B63\u5728\u6838\u5BF9\u5361\u7247\u3001\u9879\u76EE\u5F15\u7528\u548C\u5173\u8054\u6587\u4EF6\u2026", { exact: true })).toHaveCount(0);
    return d;
  }, done = async () => {
    const d = page.getByRole("dialog", { name: "\u5361\u7247\u6E05\u7406\u7ED3\u679C", exact: true });
    await expect(d).toBeVisible();
    await expect(d.getByText(/已删除 1 张卡片/)).toBeVisible();
    await d.getByRole("button", { name: "\u5B8C\u6210", exact: true }).click();
  };
  try {
    await test.step("Start a fresh isolated Go account and seed cards with actual provider writers and original PNG bytes", async () => {
      await execute(binary, ["init", "--data-root", root, "--port", "18592"]);
      expect((await cli("start")).ready).toBe(true);
      active = true;
      owner = await identity(context.request, origin);
      expect((await cli("stop")).visual.running).toBe(false);
      active = false;
      fixture = JSON.parse((await execute(helper, ["--root", root, "--owner", owner], { cwd: repo })).stdout);
      expect((await cli("start")).ready).toBe(true);
      active = true;
      await enter(page, origin);
      await expect.poll(() => page.locator('.card-family-main img.fpl-image[data-load-state="ready"]').evaluateAll((xs) => xs.length > 0 && xs.every((x) => x.complete && x.naturalWidth > 0))).toBe(true);
      await page.getByRole("button", { name: "\u5F52\u6863\u9884\u89C8\u8FC7\u671F\u5361\u7247", exact: true }).click();
      await expect(page.getByText("\u5DF2\u5F52\u6863 1 \u5F20\u5361\u7247", { exact: true })).toBeVisible();
      await archived(page);
      report.checks.push("real Go local entry; archive prerequisite; original PNG decoded");
    });
    await test.step("Keep missing candidate evidence blocked in normal and force modes on a narrow dark screen", async () => {
      await page.setViewportSize({ width: 390, height: 844 });
      await page.emulateMedia({ colorScheme: "dark" });
      const d = await remove("unknown");
      await expect(d.getByText("\u5019\u9009\u4EFB\u52A1\u8FD0\u884C\u4E2D\u6216\u7ED3\u679C\u672A\u77E5\uFF0C\u8BF7\u5148\u6838\u5BF9", { exact: true })).toBeVisible();
      await expect(d.getByRole("button", { name: "\u786E\u8BA4\u5F7B\u5E95\u5220\u9664", exact: true })).toBeDisabled();
      await d.locator(".card-cleanup-force-option input").check();
      await expect(d.getByRole("button", { name: "\u89E3\u9664\u5F15\u7528\u5E76\u5F7B\u5E95\u5220\u9664", exact: true })).toBeDisabled();
      await info.attach("unknown-candidate-retained-narrow-dark", { body: await page.screenshot({ fullPage: true }), contentType: "image/png" });
      await d.getByRole("button", { name: "\u53D6\u6D88", exact: true }).click();
      await content(fixture.cards.unknown);
      await page.setViewportSize({ width: 1440, height: 1e3 });
      await page.emulateMedia({ colorScheme: "light" });
      report.checks.push("unknown/missing candidate never executed, deleted or forced through");
    });
    await test.step("Delete an archived card with the default retain-files choice", async () => {
      const d = await remove("keep");
      await expect(d.locator(".card-cleanup-file-option input")).not.toBeChecked();
      const response = page.waitForResponse((r2) => r2.request().method() === "POST" && r2.url() === origin + base + "/deletions");
      await d.getByRole("button", { name: "\u786E\u8BA4\u5F7B\u5E95\u5220\u9664", exact: true }).click();
      const r = await response;
      expect(r.status()).toBe(200);
      const result = await r.json();
      receipts.push(result);
      expect(result.files).toEqual([]);
      await expect(page.getByText("\u5173\u8054\u6587\u4EF6\u5DF2\u4FDD\u7559\u3002", { exact: true })).toBeVisible();
      await content(fixture.cards.keep);
      await info.attach("card-deleted-original-retained", { body: await page.screenshot({ fullPage: true }), contentType: "image/png" });
      await done();
      report.checks.push("default card-only deletion retains exact original bytes");
    });
    await test.step("Explicitly remove only an unreferenced same-version original", async () => {
      const d = await remove("remove");
      await d.locator(".card-cleanup-file-option input").check();
      const response = page.waitForResponse((r2) => r2.request().method() === "POST" && r2.url() === origin + base + "/deletions");
      await d.getByRole("button", { name: "\u786E\u8BA4\u5F7B\u5E95\u5220\u9664", exact: true }).click();
      const r = await response;
      expect(r.status()).toBe(200);
      const out = await r.json();
      receipts.push(out);
      expect(out.pending_reference_updates).toBe(0);
      expect(out.files).toHaveLength(1);
      expect(out.files[0].status).toBe("deleted");
      expect((await context.request.get(origin + "/v1/files/" + fixture.cards.remove.asset + "/content")).status()).toBe(404);
      await done();
      report.checks.push("explicit cleanup removes only released exact-version file");
    });
    await test.step("Reject a stale preview and retain the card and original", async () => {
      const d = await remove("stale"), id = fixture.cards.stale.id, all = await get(base), current = all.find((x) => x.id === id);
      expect((await post(base + "/archive", { expected_revisions: { [id]: current.revision }, archived: false })).status()).toBe(200);
      const response = page.waitForResponse((r) => r.request().method() === "POST" && r.url() === origin + base + "/deletions");
      await d.getByRole("button", { name: "\u786E\u8BA4\u5F7B\u5E95\u5220\u9664", exact: true }).click();
      expect((await response).status()).toBe(409);
      await expect(d.getByRole("button", { name: "\u786E\u8BA4\u5F7B\u5E95\u5220\u9664", exact: true })).toBeDisabled();
      await expect(d.getByText(/卡片、引用或任务已变化/)).toBeVisible();
      await d.getByRole("button", { name: "\u53D6\u6D88", exact: true }).click();
      await content(fixture.cards.stale);
      report.checks.push("stale preview rejected before mutation; exact original retained");
    });
    await test.step("Force-detach typed live references while retaining nodes, prose, history and pinned originals", async () => {
      const before = await get("/v1/visual-workshop/projects/" + fixture.project + "/canvas"), d = await remove("force");
      await expect(d.getByRole("button", { name: "\u786E\u8BA4\u5F7B\u5E95\u5220\u9664", exact: true })).toBeDisabled();
      await d.locator(".card-cleanup-force-option input").check();
      await expect(d.locator(".card-cleanup-list input")).toBeEnabled();
      await d.locator(".card-cleanup-list input").check();
      await d.locator(".card-cleanup-file-option input").check();
      const response = page.waitForResponse((r2) => r2.request().method() === "POST" && r2.url() === origin + base + "/deletions");
      await d.getByRole("button", { name: "\u89E3\u9664\u5F15\u7528\u5E76\u5F7B\u5E95\u5220\u9664", exact: true }).click();
      const r = await response;
      expect(r.status()).toBe(200);
      const out = await r.json();
      receipts.push(out);
      expect(out.detached_documents).toHaveLength(1);
      expect(out.files[0].status).toBe("skipped");
      const after = await get("/v1/visual-workshop/projects/" + fixture.project + "/canvas");
      expect(after.revision).toBe(before.revision + 1);
      expect(after.nodes).toHaveLength(before.nodes.length);
      expect(after.nodes.find((n) => n.id === "kept-node").design_card_id).toBeNull();
      expect(after.nodes.find((n) => n.id === "kept-node").asset_id).toBe(fixture.cards.force.asset);
      expect(after.nodes.find((n) => n.id === "prose").text).toBe(before.nodes.find((n) => n.id === "prose").text);
      expect(after.project_card_ids).toEqual([]);
      await content(fixture.cards.force);
      await info.attach("force-unlink-keeps-project-and-original", { body: await page.screenshot({ fullPage: true }), contentType: "image/png" });
      await done();
      report.checks.push("force detaches typed references only; project/media/prose preserved");
    });
    await test.step("Choose a retained variant as the new main card", async () => {
      const d = await remove("parent");
      await expect(d.getByRole("button", { name: "\u786E\u8BA4\u5F7B\u5E95\u5220\u9664", exact: true })).toBeDisabled();
      await d.getByRole("combobox", { name: "\u4E3A\u65E7\u4E3B\u5361\u9009\u62E9\u65B0\u4E3B\u5361", exact: true }).click();
      await page.getByRole("option", { name: "\u4FDD\u7559\u53D8\u4F53", exact: true }).click();
      const response = page.waitForResponse((r2) => r2.request().method() === "POST" && r2.url() === origin + base + "/deletions");
      await d.getByRole("button", { name: "\u786E\u8BA4\u5F7B\u5E95\u5220\u9664", exact: true }).click();
      const r = await response;
      expect(r.status()).toBe(200);
      const out = await r.json();
      receipts.push(out);
      expect(out.changed_cards).toHaveLength(1);
      expect(out.changed_cards[0].id).toBe(fixture.cards.child.id);
      expect(out.changed_cards[0].parent_id).toBeNull();
      await content(fixture.cards.child);
      await done();
      report.checks.push("explicit main-card succession retains adopted image and lineage");
    });
    await test.step("Lose an actual committed response, reopen and read the same durable request without repeating deletion", async () => {
      const d = await remove("uncertain");
      let payload, committed;
      const url = origin + base + "/deletions";
      await page.route(url, async (route) => {
        payload = route.request().postDataJSON();
        const response = await route.fetch();
        expect(response.status()).toBe(200);
        committed = await response.json();
        await route.abort("connectionfailed");
      });
      await d.getByRole("button", { name: "\u786E\u8BA4\u5F7B\u5E95\u5220\u9664", exact: true }).click();
      await expect(d.getByRole("button", { name: "\u6838\u5BF9\u5E76\u91CD\u8BD5", exact: true })).toBeEnabled();
      expect(committed.request_id).toBe(payload.request_id);
      await page.unroute(url);
      await d.getByRole("button", { name: "\u53D6\u6D88", exact: true }).click();
      await expect(page.getByText("\u6709\u5220\u9664\u7ED3\u679C\u5C1A\u672A\u786E\u8BA4", { exact: true })).toBeVisible();
      await page.getByRole("button", { name: "\u6838\u5BF9\u4E0A\u6B21\u5220\u9664\uFF081 \u5F20\u5361\u7247\uFF09", exact: true }).click();
      const recovery = page.getByRole("dialog");
      await expect(recovery.getByText(/已删除 1 张卡片/)).toBeVisible();
      await expect(recovery.getByText(/删除结果尚未确认/)).toHaveCount(0);
      const again = await post(base + "/deletions", payload);
      expect(again.status()).toBe(200);
      expect(await again.json()).toEqual(committed);
      receipts.push(committed);
      await info.attach("lost-response-original-receipt-recovered", { body: await page.screenshot({ fullPage: true }), contentType: "image/png" });
      await recovery.getByRole("button", { name: "\u5B8C\u6210", exact: true }).click();
      await content(fixture.cards.uncertain);
      report.checks.push("real response deliberately dropped after commit; exact request replay reads existing receipt");
    });
    await test.step("Normally restart this isolated app and preserve its identity, all receipts, retained files and unknown evidence", async () => {
      await close(page, origin);
      expect((await cli("stop")).visual.running).toBe(false);
      active = false;
      expect((await cli("start")).ready).toBe(true);
      active = true;
      expect(await identity(context.request, origin)).toBe(owner);
      for (const receipt of receipts) expect(await get(base + "/cleanups/" + receipt.request_id)).toEqual(receipt);
      const all = await get(base);
      expect(all.find((x) => x.id === fixture.cards.unknown.id).candidate_task_ids).toEqual([fixture.missingTask]);
      expect(all.find((x) => x.id === fixture.cards.child.id).parent_id).toBeNull();
      for (const key of ["keep", "force", "unknown", "uncertain", "child", "stale"]) await content(fixture.cards[key]);
      await enter(page, origin);
      await archived(page);
      await expect(page.getByRole("button", { name: "\u5F7B\u5E95\u5220\u9664\u7ED3\u679C\u672A\u660E\u5019\u9009", exact: true })).toBeVisible();
      await info.attach("same-root-restart-unknown-evidence-retained", { body: await page.screenshot({ fullPage: true }), contentType: "image/png" });
      report.checks.push("normal same-root restart; original account, receipts, unknown evidence and retained bytes unchanged");
    });
    expect(report.pageErrors).toEqual([]);
    expect(report.modelsCalled).toBe(0);
    expect(report.externalRequests).toEqual([]);
  } finally {
    if (active) {
      await close(page, origin);
      expect((await cli("stop")).visual.running).toBe(false);
    }
    await info.attach("card-deletion-runtime-summary", { body: Buffer.from(JSON.stringify(report, null, 2)), contentType: "application/json" });
  }
});
test("original account impact preview is read-only and preserves owned cards, documents, historical cleanup receipts and unknown history", async ({ page, context, baseURL }, info) => {
  info.annotations.push({ type: "twp", description: baseURL ? "card-deletion.source-readonly" : "card-deletion.original-readonly" });
  const c = JSON.parse(await readFile(resolve(repo, ".runtime/card-deletion-verification/current.json"), "utf8")), q = JSON.parse(await readFile(resolve(repo, ".runtime/local-source.json"), "utf8")), baseline = JSON.parse(await readFile(resolve(repo, ".local/image-read-debug/account-before-embedded.json"), "utf8")), origin = baseURL || "http://127.0.0.1:" + q.visual_port, helper = resolve(c.path, "bin/card-deletion-fixture");
  const report = { writes: [], modelsCalled: 0, pageErrors: [], checks: [] };
  page.on("request", (r) => {
    const p = new URL(r.url()).pathname;
    if (p.startsWith("/v1/visual-workshop/") && !["GET", "HEAD", "OPTIONS"].includes(r.method()) && p !== base + "/deletion-impact") report.writes.push(p);
    if (r.method() === "POST" && /generation-batches|image-generations|video-generations/.test(p)) report.modelsCalled++;
  });
  page.on("pageerror", (e) => report.pageErrors.push(e.message));
  const get = async (p) => {
    const r = await context.request.get(origin + p);
    expect(r.status(), p).toBe(200);
    return r.json();
  };
  try {
    await test.step("Use the original account, inspect actual impact and cancel without deleting or retrying anything", async () => {
      await enter(page, origin);
      const owner = (await get("/v1/auth/me")).user.id;
      expect(sha(JSON.stringify(owner))).toBe(baseline.accountSHA256);
      const audit = async () => JSON.parse((await execute(helper, ["--root", q.visual_root, "--owner", owner, "--audit-only"], { cwd: repo })).stdout), before = await audit(), history = await get("/v1/amadeus/source-history"), all = await get(base), card = all.find((x) => x.archived && x.kind === "character" && !x.parent_id);
      expect(card).toBeTruthy();
      for (const force_unlink of [false, true]) {
        const r = await context.request.post(origin + base + "/deletion-impact", { headers: await headers(context, origin), data: { card_ids: [card.id], force_unlink } });
        expect(r.status()).toBe(200);
        const p = await r.json();
        expect(p.confirmation).toMatch(/^[a-f0-9]{64}$/);
        expect(p.cards.some((x) => x.card.id === card.id && x.in_scope)).toBe(true);
      }
      await archived(page);
      await page.getByRole("button", { name: "\u5F7B\u5E95\u5220\u9664" + card.title, exact: true }).click();
      const d = page.getByRole("dialog", { name: "\u5F7B\u5E95\u5220\u9664\u8BBE\u5B9A\u5361", exact: true });
      await expect(d).toBeVisible();
      await expect(d.getByText("\u6B63\u5728\u6838\u5BF9\u5361\u7247\u3001\u9879\u76EE\u5F15\u7528\u548C\u5173\u8054\u6587\u4EF6\u2026", { exact: true })).toHaveCount(0);
      await expect(d.locator(".card-cleanup-file-option input")).not.toBeChecked();
      await info.attach("original-account-delete-impact-cancelled", { body: await page.screenshot({ fullPage: true }), contentType: "image/png" });
      await d.getByRole("button", { name: "\u53D6\u6D88", exact: true }).click();
      await close(page, origin);
      expect(await audit()).toEqual(before);
      expect(await get("/v1/amadeus/source-history")).toEqual(history);
      expect(report.writes).toEqual([]);
      expect(report.modelsCalled).toBe(0);
      expect(report.pageErrors).toEqual([]);
      Object.assign(report, { before, historyUnchanged: true, cards: all.length });
      report.checks.push("original identity; real impact preview and cancel; all selected owned business row digests and public unknown history unchanged");
    });
  } finally {
    await close(page, origin);
    await info.attach("original-card-deletion-readonly-summary", { body: Buffer.from(JSON.stringify(report, null, 2)), contentType: "application/json" });
  }
});
