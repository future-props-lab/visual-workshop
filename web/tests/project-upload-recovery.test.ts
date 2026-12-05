import { describe, expect, it, vi } from "vitest";
import { ProjectUploadRecovery } from "../src/features/files/projectUploadRecovery";

describe("project upload attempt identity", () => {
  it("retains an explicit job ID and only reads the receipt after a lost acknowledgement", async () => {
    const recovery = new ProjectUploadRecovery<{ id: string }>();
    const post = vi.fn().mockRejectedValue(new Error("lost response"));
    const receipt = vi.fn().mockResolvedValue({ request_id: "job", state: "completed", file: { id: "asset" } });
    const job = { file: {}, scope: "service/account/project", requestId: "job", post, receipt, verifyScope: vi.fn() };
    await expect(recovery.run(job)).rejects.toThrow("lost response");
    await expect(recovery.run(job)).resolves.toEqual({ id: "asset" });
    expect(post).toHaveBeenCalledExactlyOnceWith("job");
    expect(receipt).toHaveBeenCalledExactlyOnceWith("job");
  });
  it("never POSTs again for pending or absent receipts, including concurrent retries", async () => {
    const recovery = new ProjectUploadRecovery(() => "generated");
    const post = vi.fn().mockRejectedValue(new Error("unknown"));
    const receipt = vi.fn().mockResolvedValue({ request_id: "generated", state: "pending" });
    const options = { file: {}, scope: "owner", post, receipt, verifyScope: vi.fn() };
    await expect(recovery.run(options)).rejects.toThrow();
    await Promise.allSettled([recovery.run(options), recovery.run(options)]);
    receipt.mockRejectedValueOnce(new Error("404 not observed yet"));
    await expect(recovery.run(options)).rejects.toThrow("404");
    expect(post).toHaveBeenCalledTimes(1);
    expect(receipt).toHaveBeenCalledTimes(2);
  });
  it("isolates attempts by account/service/project and distinct explicit actions rather than content", async () => {
    let n = 0;
    const recovery = new ProjectUploadRecovery(() => `operation-${++n}`);
    const post = vi.fn().mockResolvedValue({ id: "asset" });
    const options = { file: {}, scope: "service/A/project", post, receipt: vi.fn(), verifyScope: vi.fn() };
    await recovery.run(options);
    await recovery.run({ ...options, scope: "service/B/project" });
    await recovery.run({ ...options, scope: "service/A/another-project" });
    await recovery.run({ ...options, file: {} });
    await recovery.run({ ...options, requestId: "explicit-second-action" });
    expect(post.mock.calls.map(([id]) => id)).toEqual(["operation-1", "operation-2", "operation-3", "operation-4", "explicit-second-action"]);
  });
  it("blocks stale results after an account switch and mismatched receipt identities", async () => {
    const recovery = new ProjectUploadRecovery(() => "operation");
    const options = { file: {}, scope: "A", post: vi.fn().mockResolvedValue({ id: "private" }), receipt: vi.fn().mockResolvedValue({ request_id: "other", state: "completed", file: { id: "other" } }), verifyScope: vi.fn().mockRejectedValue(new Error("account switched")) };
    await expect(recovery.run(options)).rejects.toThrow("account switched");
    await expect(recovery.run(options)).rejects.toThrow("不会重新上传");
    expect(options.post).toHaveBeenCalledTimes(1);
  });
});
