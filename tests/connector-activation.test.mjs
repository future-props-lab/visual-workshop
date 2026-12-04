import test from "node:test";
import assert from "node:assert/strict";
import { apply } from "../lib/visual/index.js";
test("rejects a stale local binding tool before registering any route or effect", () => {
  const effects = [];
  const ctx = {
    tools: {
      get: (name) => (name === "fpl_visual_binding" ? {} : undefined),
      register: () => assert.fail("registered before duplicate check"),
    },
    effect: (fn) => effects.push(fn),
    inject: () =>
      assert.fail("installed host transport before duplicate check"),
  };
  assert.throws(
    () =>
      apply(ctx, {
        endpoint: "http://127.0.0.1:9360",
        credentialFile: "/private/tmp/fpl-unused-credential.json",
      }),
    /旧连接器.*fpl_visual_binding/,
  );
  assert.deepEqual(effects, []);
});
