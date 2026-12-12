// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest";
import { postSse } from "../src/platform/api/sse";
import { ApiError } from "@fpl/http-errors";

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = "dsh_visual_workshop_csrf=; max-age=0";
});

function fixture(response: Response) {
  const send = vi.fn(async (_url: string, _init: RequestInit) => response);
  vi.stubGlobal("fetch", send);
  const start = (onEvent: (value: unknown) => void) =>
    postSse({
      path: "/v1/events",
      body: { input: "demo" },
      signal: new AbortController().signal,
      onEvent,
      defaultErrorMessage: "failed",
    });
  return { send, start };
}

it("preserves callback failures and never repeats the POST", async () => {
  const response = new Response('data: {"ok":true}\n\n');
  const { send, start } = fixture(response);
  const failure = new Error("consumer failed");
  await expect(
    start(() => {
      throw failure;
    }),
  ).rejects.toBe(failure);
  expect(send).toHaveBeenCalledTimes(1);
  expect(response.body!.locked).toBe(false);
});

it("releases the reader on success and sends the host CSRF header", async () => {
  document.cookie = "dsh_visual_workshop_csrf=local";
  const response = new Response('data: {"n":1}\n\n');
  const { send, start } = fixture(response);
  const callback = vi.fn();
  await start(callback);
  expect(callback).toHaveBeenCalledWith({ n: 1 });
  expect(send.mock.calls[0][1]).toMatchObject({
    method: "POST",
    credentials: "include",
    headers: { "X-CSRF-Token": "local", Accept: "text/event-stream" },
  });
  expect(response.body!.locked).toBe(false);
});

it("uses the existing ApiError code only for malformed event JSON", async () => {
  const response = new Response("data: invalid\n\n");
  const { start } = fixture(response);
  const result = await start(vi.fn()).catch((error) => error);
  expect(result).toBeInstanceOf(ApiError);
  expect(result.problem.code).toBe("invalid_sse_event");
  expect(response.body!.locked).toBe(false);
});
