// Per-window, per-actor memory only. No token, account state, or request payload
// is written to browser storage. This capability cannot be restored from JSON.
import { ApiError, apiErrorMessage } from "@platform/api/errors";

export type GenerationRequestKind = "task" | "batch";
export type GenerationRequestReceipt<T> = {
  request_id: string;
  state: "preparing" | "active" | "aborted";
  result_kind: GenerationRequestKind;
  result?: T;
};
export class GenerationRequestScope {
  private live = true;
  constructor(readonly owner: string, readonly service: string, readonly application: string,
    private readonly current: () => boolean = () => true) {
    if (!owner || !service || application !== "dsh-visual-workshop") throw new Error("尚未确认当前账号与生成服务，请重新登录后操作。");
  }
  revoke() { this.live = false; }
  check() { if (!this.live || !this.current()) throw new Error("账号或服务已切换；原生成请求保留，不以新身份继续。"); }
}
export class GenerationRequestPending extends Error {
  constructor(readonly requestId: string, readonly state: "unknown" | "preparing" | "aborted") {
    super(`请求 ${requestId} ${state === "aborted" ? "准备已中止，历史事实已保留" : state === "preparing" ? "仍在准备" : "结果尚未确认"}；请核对原请求，不会自动重复生成。`);
  }
}
/** The server proved that no intake, and therefore no paid task, was created. */
export class GenerationRequestRejected extends Error {
  constructor(readonly requestId: string, detail?: string) {
    super(detail ? `本次生成请求未被接收：${detail}` : "应用正在保存或更新，本次生成请求未被接收。请稍后再点生成。");
  }
}
export class GenerationRequestIntent<Input, Result extends { id: string; project_id: string }> {
  readonly requestId = crypto.randomUUID();
  private readonly body: string;
  private issued = false;
  private result?: Result;
  private rejected?: GenerationRequestRejected;
  private flight?: Promise<Result>;
  constructor(readonly scope: GenerationRequestScope, readonly kind: GenerationRequestKind,
    readonly project: string, input: Input) {
    scope.check();
    if (!project) throw new Error("生成项目未确认。");
    this.body = JSON.stringify(input);
  }
  get pending() { return this.issued && !this.result && !this.rejected; }
  get completed() { return !!this.result; }
  private accept(result: Result) {
    if (!result || typeof result.id !== "string" || !result.id || result.project_id !== this.project)
      throw new Error("生成回执与原项目不一致；保留原请求，不能重复提交。");
    this.result = JSON.parse(JSON.stringify(result)) as Result;
    this.scope.check();
    return JSON.parse(JSON.stringify(this.result)) as Result;
  }
  send(post: (body: Input, requestId: string) => Promise<Result>): Promise<Result> {
    this.scope.check();
    if (this.rejected) return Promise.reject(this.rejected);
    if (this.result) return Promise.resolve(this.accept(this.result));
    if (this.flight) return this.flight;
    if (this.issued) return Promise.reject(new GenerationRequestPending(this.requestId, "unknown"));
    // Consume before invoking the transport, including synchronous throws.
    this.issued = true;
    this.flight = Promise.resolve().then(() => { this.scope.check(); return post(JSON.parse(this.body) as Input, this.requestId); })
      .then(result => this.accept(result))
      .catch(error => {
        this.scope.check();
        // The server checked its intake store: an absent or aborted record proves
        // nothing was admitted, so the original reason can be shown and retried.
        if (error instanceof ApiError && error.problem.code === "generation_request_not_admitted") {
          this.rejected = new GenerationRequestRejected(this.requestId, apiErrorMessage(error));
          throw this.rejected;
        }
        if (error instanceof ApiError && error.status === 409 && error.problem.code === "application_stopping") {
          this.rejected = new GenerationRequestRejected(this.requestId);
          throw this.rejected;
        }
        throw new GenerationRequestPending(this.requestId, "unknown");
      })
      .finally(() => { this.flight = undefined; });
    return this.flight;
  }
  observe(get: (requestId: string) => Promise<GenerationRequestReceipt<Result>>): Promise<Result> {
    this.scope.check();
    if (this.rejected) return Promise.reject(this.rejected);
    if (this.result) return Promise.resolve(this.accept(this.result));
    if (this.flight) return this.flight;
    if (!this.issued) return Promise.reject(new Error("此生成意图尚未提交，不能伪装成已知任务。"));
    this.flight = Promise.resolve().then(() => { this.scope.check(); return get(this.requestId); })
      .then(receipt => {
        this.scope.check();
        if (receipt.request_id !== this.requestId || receipt.result_kind !== this.kind || !["preparing", "active", "aborted"].includes(receipt.state))
          throw new Error("原生成回执范围不一致。");
        // An aborted preparation never admitted or paid for a task; only a row
        // that is still preparing has to stay with its original request ID.
        if (receipt.state === "aborted") {
          this.rejected = new GenerationRequestRejected(this.requestId, "原请求的准备已中止，没有生成任务");
          throw this.rejected;
        }
        if (receipt.state !== "active") throw new GenerationRequestPending(this.requestId, receipt.state);
        return this.accept(receipt.result as Result);
      }).catch(error => {
        this.scope.check();
        if (error instanceof GenerationRequestPending || error instanceof GenerationRequestRejected) throw error;
        // Even 404 is no evidence that an in-flight POST did not happen.
        throw new GenerationRequestPending(this.requestId, "unknown");
      }).finally(() => { this.flight = undefined; });
    return this.flight;
  }
}
