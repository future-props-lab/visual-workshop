import { randomUUID } from "node:crypto";
import AjvModule from "ajv/dist/2020.js";
import {
  canvasEntitySchema,
  editorSchema,
  operationSummary,
  names,
} from "./approval-schema.js";

const Ajv = (AjvModule as any).default || AjvModule;
const json = (value: any) => JSON.stringify(value);
const clone = <T>(value: T): T => structuredClone(value);
const failure = (message: string, status = 400) =>
  Object.assign(new Error(message), { status });
type Pending = {
  id: string;
  session: string;
  identity: string;
  spec: any;
  args: any;
  snapshot: any;
  title: string;
  version: number;
  status: string;
  message?: string;
  exec: any;
  resolve: (args: any) => void;
  reject: (error: Error) => void;
  cleanup: () => void;
  busy: boolean;
};

/** A mandatory human gate for provider mutations. Uses the existing DSH Connection, not a server. */
export class MutationApprovals {
  private entries = new Map<string, Pending>();
  private ready = false;
  private ajv = new Ajv({ strict: false, validateFormats: false });
  private registration: any;
  constructor(
    private ctx: any,
    private client: any,
    private bindings: any,
    private canvasSchema: any,
  ) {
    this.registration = ctx.inject(["connection"], (scope: any) => {
      scope.effect(() =>
        scope.connection.fetch.register({
          path: "/api/fpl-visual-approvals",
          methods: ["GET", "POST"],
          requestBody: "buffered",
          fetch: (req: Request) => this.respond(req),
        }),
      );
      scope.effect(() => {
        this.ready = true;
        return () => {
          this.ready = false;
          this.cancelAll();
        };
      });
    });
    ctx.effect(() => () => {
      this.cancelAll();
      this.entries.clear();
      this.registration.dispose();
    });
  }
  private cancelAll() {
    for (const p of this.entries.values())
      if (p.status === "pending" || p.status === "checking")
        this.cancel(p, "审批已失效，请重新发起操作");
  }
  private emit(p: Pending, start = false) {
    p.exec.agent.session.append(
      start ? "fpl-visual/approval-start" : "fpl-visual/approval-update",
      {
        id: p.id,
        ...(p.exec.callId ? { toolCallId: p.exec.callId } : {}),
        title: p.title,
        status: p.status,
        version: p.version,
        summary: operationSummary(p.spec, p.args, p.snapshot),
        ...(p.message ? { message: p.message } : {}),
        // Final approved parameters remain auditable without retaining credentials or live handles.
        ...(p.status === "executing" || p.status === "completed"
          ? { approvedArgs: clone(p.args) }
          : {}),
      },
    );
  }
  private cancel(p: Pending, message: string) {
    p.status = "cancelled";
    p.message = message;
    p.cleanup();
    try {
      this.emit(p);
    } finally {
      p.reject(failure(message, 410));
    }
  }
  private async capture(
    spec: any,
    args: any,
    session: string,
    signal: AbortSignal,
  ) {
    const { identity } = await this.client.credentials();
    if (spec.name === "fpl_visual_create_project")
      return { identity, snapshot: null };
    const binding = await this.bindings.get(session, identity);
    if (!binding) throw failure("项目未绑定", 403);
    if (args.path?.project_id && args.path.project_id !== binding.project_id)
      throw failure("项目与当前会话绑定不符", 403);
    const snapshot =
      spec.name === "fpl_visual_cancel_task"
        ? await this.client.request(
            "GET",
            "/v1/visual-workshop/generation-tasks/{task_id}",
            { path: args.path },
            signal,
          )
        : await this.client.request(
            "GET",
            "/v1/visual-workshop/projects/{project_id}/canvas",
            { path: { project_id: binding.project_id } },
            signal,
          );
    if (snapshot.project_id !== binding.project_id)
      throw failure("对象不属于当前项目", 403);
    return { identity, snapshot };
  }
  private revision(p: Pending) {
    if (!p.snapshot || !Number.isInteger(p.snapshot.revision)) return;
    if (p.spec.name === "fpl_visual_generate")
      p.args.body.expected_canvas_revision = p.snapshot.revision;
    else if ("expected_revision" in p.args.body)
      p.args.body.expected_revision = p.snapshot.revision;
  }
  private validate(p: Pending, args: any) {
    const valid = this.ajv.compile(p.spec.inputSchema);
    if (!valid(args))
      throw failure("参数不符合工坊契约：" + this.ajv.errorsText(valid.errors));
    if (p.spec.name === "fpl_visual_edit_canvas") {
      // Validate values against the provider's actual entity union, including future node variants.
      const nodes = new Map(
        (p.snapshot?.nodes || []).map((n: any) => [n.id, n]),
      );
      const edges = new Map(
        (p.snapshot?.edges || []).map((n: any) => [n.id, n]),
      );
      for (const op of args.body.operations) {
        const entities = op.entity === "node" ? nodes : edges;
        if (op.action === "insert" || op.action === "update") {
          if (op.value?.id !== undefined && op.value.id !== op.id)
            throw failure("节点或连线 ID 必须与审批对象一致");
          const value = {
            ...(op.action === "update" ? (entities.get(op.id) as any) : {}),
            ...op.value,
            id: op.id,
          };
          const validEntity = this.ajv.compile({
            $defs: this.canvasSchema.$defs,
            ...canvasEntitySchema(this.canvasSchema, op.entity),
          });
          if (!validEntity(value))
            throw failure(
              "节点或连线参数无效：" + this.ajv.errorsText(validEntity.errors),
            );
          entities.set(op.id, value);
        } else if (op.action === "remove") entities.delete(op.id);
      }
    }
  }
  private view(p: Pending) {
    return {
      id: p.id,
      title: p.title,
      status: p.status,
      version: p.version,
      message: p.message,
      args: clone(p.args),
      schema: editorSchema(p.spec, p.args, p.snapshot, this.canvasSchema),
      summary: operationSummary(p.spec, p.args, p.snapshot),
      targets: p.snapshot?.nodes || [],
      affectedEdges: p.snapshot?.edges || [],
      revision: p.snapshot?.revision,
      tool: p.spec.name,
      note:
        p.spec.name === "fpl_visual_edit_canvas"
          ? "仅保存画布变更，不启动生成。"
          : p.spec.name === "fpl_visual_generate"
            ? "同意后将提交生成任务，可能产生模型调用费用。"
            : "仅在你同意后执行本次操作。",
    };
  }
  async run(
    spec: any,
    args: any,
    exec: any,
    execute: (args: any) => Promise<any>,
  ) {
    if (!this.ready || !exec.agent?.session?.append)
      throw failure("DSH 审批界面不可用，未执行操作", 503);
    exec.signal.throwIfAborted();
    const session = String(
      exec.agent.sessionId || exec.agent.session.id || exec.agent.id || "",
    );
    const captured = await this.capture(spec, args, session, exec.signal);
    exec.signal.throwIfAborted();
    const id = randomUUID();
    let settle!: (args: any) => void, reject!: (error: Error) => void;
    const decision = new Promise<any>((resolve, no) => {
      settle = resolve;
      reject = no;
    });
    const p: Pending = {
      id,
      session,
      ...captured,
      spec,
      args: clone(args),
      title: spec.title,
      exec,
      version: 1,
      status: "pending",
      busy: false,
      resolve: settle,
      reject,
      cleanup: () => {},
    };
    if (
      spec.name === "fpl_visual_edit_canvas" &&
      args.body.operations.length === 1
    ) {
      const op = args.body.operations[0];
      p.title = `${names[op.action] || op.action}画布${names[op.entity] || op.entity}`;
    }
    // An approval owns a fresh idempotency key; edited parameters never reuse an earlier request.
    if (spec.name === "fpl_visual_edit_canvas") p.args.body.request_id = id;
    this.revision(p);
    const abort = () => {
      if (p.status === "pending" || p.status === "checking")
        this.cancel(p, "运行已取消，未执行操作");
    };
    p.cleanup = () => exec.signal.removeEventListener("abort", abort);
    // Bound memory without ever evicting a live approval.
    for (const [key, entry] of this.entries)
      if (
        this.entries.size >= 128 &&
        !["pending", "checking", "executing"].includes(entry.status)
      )
        this.entries.delete(key);
    if (this.entries.size >= 128)
      throw failure("待处理操作过多，请先处理已有审批", 429);
    this.entries.set(id, p);
    exec.signal.addEventListener("abort", abort, { once: true });
    try {
      this.emit(p, true);
      const approved = await decision;
      exec.signal.throwIfAborted();
      const result = await execute(approved);
      p.status = "completed";
      p.message = "操作已完成";
      this.emit(p);
      return result;
    } catch (error: any) {
      if (p.status === "executing") {
        p.status = "failed";
        p.message = "执行未确认成功，请查询工坊状态；不会自动重试。";
        this.emit(p);
      }
      throw error;
    } finally {
      p.cleanup();
    }
  }
  private async respond(request: Request) {
    try {
      const url = new URL(request.url),
        p = this.entries.get(url.searchParams.get("id") || "");
      if (!p) throw failure("审批已过期，请重新发起操作", 410);
      if (url.searchParams.get("session") !== p.session)
        throw failure("审批不属于当前会话", 403);
      const { identity } = await this.client.credentials();
      if (identity !== p.identity)
        throw failure("工坊账号已变化，请重新发起操作", 403);
      if (request.method === "GET")
        return Response.json(this.view(p), {
          headers: { "Cache-Control": "no-store" },
        });
      const origin = request.headers.get("origin");
      if (
        (origin && origin !== url.origin) ||
        request.headers.get("sec-fetch-site") === "cross-site" ||
        !request.headers.get("content-type")?.startsWith("application/json")
      )
        throw failure("请求来源无效", 403);
      const raw = await request.text();
      if (raw.length > 2_000_000) throw failure("审批参数过大", 413);
      const body = JSON.parse(raw);
      if (p.status !== "pending" || p.busy)
        throw failure("此操作已处理或正在执行", 409);
      if (body.version !== p.version)
        throw failure("审批内容已更新，请重新载入", 409);
      if (body.action === "reject") {
        p.status = "rejected";
        p.message = "你已拒绝，未执行操作";
        p.cleanup();
        this.emit(p);
        p.reject(failure(p.message, 403));
        return Response.json(this.view(p));
      }
      if (body.action !== "approve") throw failure("未知审批操作");
      if (json(body.args?.path) !== json(p.args.path))
        throw failure("不能修改审批所属项目或路径", 403);
      if (p.spec.name === "fpl_visual_edit_canvas") {
        const targets = (args: any) =>
          (args?.body?.operations || []).map(({ action, entity, id }: any) => ({
            action,
            entity,
            id,
          }));
        if (json(targets(body.args)) !== json(targets(p.args)))
          throw failure("不能改变本次审批的操作范围，请重新发起提议", 403);
      }
      p.busy = true;
      try {
        const candidate = clone(body.args);
        // Hidden concurrency fields are owned by the gate, never by the submitted form.
        for (const key of [
          "request_id",
          "expected_revision",
          "expected_canvas_revision",
        ]) {
          if (key in p.args.body) candidate.body[key] = p.args.body[key];
          else delete candidate.body[key];
        }
        const current = await this.capture(
          p.spec,
          candidate,
          p.session,
          p.exec.signal,
        );
        p.exec.signal.throwIfAborted();
        if (current.identity !== p.identity)
          throw failure("工坊账号已变化", 403);
        if (p.status !== "pending") throw failure("审批已失效", 410);
        this.validate({ ...p, snapshot: current.snapshot }, candidate);
        if (current.snapshot?.revision !== p.snapshot?.revision) {
          p.args = candidate;
          p.snapshot = current.snapshot;
          this.revision(p);
          p.version++;
          p.message =
            "工坊内容已变化，已保留你的参数，请核对最新影响后再次同意。";
          this.emit(p);
          return Response.json(this.view(p), { status: 409 });
        }
        p.args = candidate;
        p.status = "executing";
        p.message = "已同意，正在执行";
        p.cleanup();
        this.emit(p);
        p.resolve(clone(candidate));
        return Response.json(this.view(p));
      } finally {
        p.busy = false;
      }
    } catch (error: any) {
      return Response.json(
        { error: error.message },
        {
          status: error.status || 400,
          headers: { "Cache-Control": "no-store" },
        },
      );
    }
  }
}
