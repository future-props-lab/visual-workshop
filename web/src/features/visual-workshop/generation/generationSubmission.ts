import { createGenerationTask, type GenerationTaskInput, type GenerationTask } from "../api";
import { GenerationRequestIntent, type GenerationRequestScope } from "./generationRequest";
import { getGenerationRequest } from "./generationRequestClient";
export type GenerationSubmissionCallbacks = {
  canvasNodeId?: string;
  onBeforeSubmit?: () => Promise<number | void>;
  onTaskCreated?: (task: GenerationTask) => void | Promise<void>;
};
export type GenerationSubmissionInput = { body: GenerationTaskInput; count?: number; followupBody?: GenerationTaskInput };

// One explicit click, with one distinct child key for each serial task. A
// recovery only observes the already-issued child; it cannot start the rest.
export class GenerationSubmission {
  private readonly input: GenerationSubmissionInput;
  private intents: GenerationRequestIntent<GenerationTaskInput, GenerationTask>[] = [];
  private accepted: GenerationTask[] = [];
  private delivered = new Set<number>();
  private flight?: Promise<GenerationTask[]>;
  private started = false;
  deliveryUnconfirmed = false;
  constructor(private readonly scope: GenerationRequestScope, private readonly project: string,
    input: GenerationSubmissionInput, private readonly callbacks: GenerationSubmissionCallbacks) {
    scope.check(); this.input = JSON.parse(JSON.stringify(input));
    const count = this.input.count ?? 1;
    if (!Number.isInteger(count) || count < 1 || count > 9) throw new Error("生成数量无效。");
  }
  get requestIds() { return this.intents.map(intent => intent.requestId); }
  get remaining() { return (this.input.count ?? 1) - this.accepted.length; }
  private async deliver(index: number, task: GenerationTask) {
    this.scope.check();
    this.accepted[index] = task;
    if (!this.delivered.has(index)) {
      // A callback can itself lose acknowledgement. Do not replay its side effects.
      this.delivered.add(index);
      try { await this.callbacks.onTaskCreated?.(task); }
      catch { this.deliveryUnconfirmed = true; throw new Error(`任务已接受（${task.id}），但节点关联保存未确认；请查看生成任务，原提交不会重复。`); }
    }
    this.scope.check();
  }
  run(): Promise<GenerationTask[]> {
    this.scope.check();
    if (this.flight) return this.flight;
    const work = this.started ? this.recover() : this.start();
    this.started = true;
    this.flight = work.finally(() => { this.flight = undefined; });
    return this.flight;
  }
  private async start() {
    const { body, count = 1, followupBody } = this.input;
    for (let index = 0; index < count; index++) {
      this.scope.check();
      let next = index === 0 ? body : (followupBody ?? body);
      if (index > 0 && this.callbacks.canvasNodeId && this.callbacks.onBeforeSubmit) {
        const revision = await this.callbacks.onBeforeSubmit();
        this.scope.check();
        next = { ...next, canvas_node_id: this.callbacks.canvasNodeId,
          expected_canvas_revision: typeof revision === "number" ? revision : undefined };
      }
      const intent = new GenerationRequestIntent<GenerationTaskInput, GenerationTask>(this.scope, "task", this.project, next);
      this.intents.push(intent);
      const task = await intent.send((input, key) => createGenerationTask(this.project, input, key));
      await this.deliver(index, task);
    }
    return [...this.accepted];
  }
  private async recover() {
    // At most one submitted child can be unknown because issuance is serial.
    for (let index = 0; index < this.intents.length; index++) {
      const task = await this.intents[index].observe(getGenerationRequest<GenerationTask>);
      await this.deliver(index, task);
    }
    return [...this.accepted];
  }
}
export function submitGenerationTasks(intent: GenerationSubmission) { return intent.run(); }
