import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:http";
import { mkdtemp, mkdir, writeFile, chmod, rm } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { apply } from "../src/index.mjs";
import { applicationRequest } from "../src/client.mjs";

const root = fileURLToPath(new URL("../", import.meta.url));
test("registers only a ready owned service, calls declared tools, and supports explicit connection-only mode on unload", async () => {
  await mkdir(root + ".local", { recursive: true });
  const temporary = await mkdtemp(root + ".local/plugin-");
  const applications = new Map();
  let active = 0;
  const cleanups = [];
  const server = createServer((request, response) => {
    response.setHeader("Content-Type", "application/json");
    if (request.url === "/ready")
      return response.end(
        JSON.stringify({ status: "ready", application: "dsh-visual-workshop" }),
      );
    if (request.headers.authorization !== "Bearer isolated-plugin-token") {
      response.writeHead(403).end("{}");
      return;
    }
    if (request.url === "/v1/visual-workshop/projects")
      return response.end(
        JSON.stringify({ items: [{ id: "project-1", title: "独立项目" }] }),
      );
    if (request.url === "/v1/visual-workshop/projects/project-1/snapshot") {
      response.setHeader("Content-Type", "application/zip");
      return response.end(Buffer.from("isolated-export"));
    }
    response.writeHead(404).end("{}");
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  const endpoint = "http://127.0.0.1:" + server.address().port;
  const file = temporary + "/plugin.json";
  await writeFile(
    file,
    JSON.stringify({ endpoint, token: "isolated-plugin-token" }),
    { mode: 0o600 },
  );
  const ctx = {
    inject() { return { dispose() {} }; },
    effect(fn) {
      const dispose = fn();
      if (dispose) cleanups.push(dispose);
    },
    dshCore: {
      registerApplication(app) {
        assert.equal(
          active,
          0,
          "registration must be replaced, not duplicated",
        );
        active++;
        applications.set(app.id, app);
        return () => {
          active--;
          applications.delete(app.id);
        };
      },
      async importResource(data, metadata) {
        assert.equal(Buffer.from(data).toString(), "isolated-export");
        return { id: "core-resource", ...metadata };
      },
    },
  };
  try {
    for await (const dispose of apply(ctx, {
      endpoint,
      credentialFile: file,
      manageService: false,
    }))
      cleanups.push(dispose);
    for (
      let i = 0;
      i < 100 && !applications.get("visual-workshop")?.dashboard.url;
      i++
    )
      await new Promise((r) => setTimeout(r, 10));
    const app = applications.get("visual-workshop");
    assert.equal(app.dashboard.url, endpoint + "/apps/visual-workshop");
    const context = {
      signal: new AbortController().signal,
      sessionId: "isolated",
    };
    const projects = await app.tools
      .find((tool) => tool.name === "list_projects")
      .execute({}, context);
    assert.equal(projects.items[0].id, "project-1");
    const operations = await app.tools
      .find((tool) => tool.name === "list_operations")
      .execute({}, context);
    assert.ok(
      operations.some((op) => op.path === "/v1/visual-workshop/projects"),
    );
    const list = operations.find(
      (op) => op.method === "GET" && op.path === "/v1/visual-workshop/projects",
    );
    const result = await app.tools
      .find((tool) => tool.name === "request")
      .execute({ operation_id: list.operation_id }, context);
    assert.equal(result.items.length, 1);
    const exported = await applicationRequest(
      ctx,
      { credentialFile: file },
      new URL(endpoint),
      "visual-workshop",
      {
        method: "GET",
        path: "/v1/visual-workshop/projects/{project_id}/snapshot",
      },
      { path: { project_id: "project-1" } },
      context,
    );
    assert.equal(exported.resource.id, "core-resource");
    await chmod(file, 0o644);
    await assert.rejects(
      () => app.tools[0].execute({}, context),
      /仅所有者可读/,
    );
    for (const dispose of cleanups.splice(0).reverse()) await dispose();
    assert.equal(applications.size, 0);
    assert.equal((await fetch(endpoint + "/ready")).status, 200);
  } finally {
    for (const dispose of cleanups.splice(0).reverse()) await dispose();
    await new Promise((resolve) => server.close(resolve));
    await rm(temporary, { recursive: true });
  }
});
test("rejects nonlocal addresses and URLs carrying credentials", () => {
  for (const endpoint of [
    "https://example.com",
    "http://user:pass@127.0.0.1:9360",
    "http://127.0.0.1:9360/?token=x",
  ])
    assert.throws(() => apply({}, { endpoint }), /本机独立服务地址/);
});

test("managed enable waits for service start; unload stops it and failure never registers", async () => {
  const events = [],
    cleanups = [];
  const service = {
    async start() {
      events.push("start");
    },
    async stop() {
      events.push("stop");
    },
  };
  const ctx = {
    inject() { return { dispose() {} }; },
    dshCore: {
      manageLocalService(options) {
        assert.equal(options.id, "dsh-visual-workshop");
        return service;
      },
      registerApplication() {
        events.push("register");
        return () => events.push("unregister");
      },
    },
  };
  for await (const dispose of apply(ctx, {
    endpoint: "http://127.0.0.1:9",
    serviceDirectory: "/isolated/service",
  }))
    cleanups.push(dispose);
  assert.deepEqual(events.slice(0, 2), ["start", "register"]);
  for (const dispose of cleanups.reverse()) await dispose();
  assert.equal(events.at(-1), "stop");
  assert.ok(events.indexOf("unregister") < events.indexOf("stop"));
  const failed = apply(
    {
      dshCore: {
        manageLocalService() {
          return {
            start: async () => {
              throw new Error("isolated start failure");
            },
            stop: async () => {},
          };
        },
        registerApplication() {
          assert.fail("registered failed service");
        },
      },
    },
    { endpoint: "http://127.0.0.1:9", serviceDirectory: "/isolated/service" },
  );
  await assert.rejects(async () => {
    for await (const dispose of failed) cleanups.push(dispose);
  }, /isolated start failure/);
});
