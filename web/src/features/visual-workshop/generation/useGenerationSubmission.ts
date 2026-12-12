import { useContext, useLayoutEffect, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { GenerationIdentityContext } from "./generationIdentity";
import { createGenerationBatch, type ImageGenerationBatchInput, type GenerationBatch } from "../api";
import { GenerationSubmission, type GenerationSubmissionInput, type GenerationSubmissionCallbacks } from "./generationSubmission";
import { GenerationRequestIntent, GenerationRequestScope, GenerationRequestRejected, GenerationRequestPending } from "./generationRequest";
import { getGenerationRequest } from "./generationRequestClient";
import { visualWorkshopQueryKeys as visualKeys } from "../queryKeys";
import { apiErrorMessage } from "@platform/api/errors";

function errorMessage(error: unknown) { return apiErrorMessage(error, "生成请求尚未确认，请核对原请求。"); }
type TaskPending = { kind: "task"; input: GenerationSubmissionInput; intent: GenerationSubmission };
type BatchPending = { kind: "batch"; input: ImageGenerationBatchInput; intent: GenerationRequestIntent<ImageGenerationBatchInput, GenerationBatch>; delivered: boolean; deliveryUnconfirmed: boolean };
type Pending = TaskPending | BatchPending;
type SubmissionSlot = {
  scope?: GenerationRequestScope;
  pending?: Pending;
};
export function useGenerationSubmission({ projectId, canvasNodeId, onBeforeSubmit, onTaskCreated, onBatchCreated, layout, setNotice }:
  GenerationSubmissionCallbacks & { projectId: string; onBatchCreated?: (batch: GenerationBatch) => void | Promise<void>; layout: "canvas" | "workbench"; setNotice: (notice: string) => void }) {
  const client = useQueryClient();
  const identity = useContext(GenerationIdentityContext);
  const owner = identity?.owner ?? "";
  const service = identity?.service ?? "";
  const key = JSON.stringify([owner, service, projectId, canvasNodeId ?? ""]);
  // Keep pending work in the drawer. A → B → A must never revive A's old callbacks.
  const slot = useRef<{ key: string; holder: SubmissionSlot } | null>(null);
  const holder = slot.current?.key === key ? slot.current.holder : {};
  useLayoutEffect(() => {
    slot.current = { key, holder };
    return () => { slot.current = null; };
  }, [key, holder]);
  const current = () => slot.current?.holder === holder;
  const scope = () => {
    if (!owner || !service) throw new Error("尚未确认当前账号与生成服务，请重新登录后生成。");
    holder.scope ??= new GenerationRequestScope(owner, service, "dsh-visual-workshop", current);
    holder.scope.check();
    return holder.scope;
  };
  const [, changed] = useState(0);
  const refreshed = () => { if (current()) changed(n => n + 1); };
  const notify = (text: string) => { if (current()) setNotice(text); };
  const rejected = (error: unknown) => {
    if (!(error instanceof GenerationRequestRejected)) return;
    // Only an explicit pre-intake rejection releases the pending controls.
    // No retry is scheduled; the next click creates a new user intent.
    holder.pending = undefined;
  };
  const autoChecked = useRef(new Set<string>());
  // Read the original request back automatically; only an inconclusive read keeps
  // the explicit controls. Nothing here ever resubmits paid work.
  const verifyUnknown = (error: unknown) => {
    if (!(error instanceof GenerationRequestPending) || !holder.pending) return;
    if (autoChecked.current.has(error.requestId)) return;
    autoChecked.current.add(error.requestId);
    const pending = holder.pending;
    setTimeout(() => {
      if (!current() || pending !== holder.pending) return;
      if (pending?.kind === "task") createMutation.mutate(pending.input);
      if (pending?.kind === "batch") createBatchMutation.mutate(pending.input);
    }, 0);
  };
  const createMutation = useMutation({
    mutationKey: ["visual-generation", "task", key],
    retry: false,
    mutationFn: async (input: GenerationSubmissionInput) => {
      const active = scope();
      if (holder.pending?.kind === "batch") throw new Error("请先核对原宫格请求，或明确另发新生成。");
      if (!holder.pending) holder.pending = { kind: "task", input, intent: new GenerationSubmission(active, projectId, input, { canvasNodeId, onBeforeSubmit, onTaskCreated }) };
      refreshed();
      const pending = holder.pending;
      const tasks = await pending.intent.run(); active.check();
      const remaining = pending.intent.remaining;
      if (holder.pending === pending) holder.pending = undefined;
      return { tasks, remaining, deliveryUnconfirmed: pending.intent.deliveryUnconfirmed };
    },
    onSuccess: ({ tasks, remaining, deliveryUnconfirmed }) => {
      if (!current()) return;
      notify(deliveryUnconfirmed ? "原任务已确认接受，但节点关联保存仍未确认；请查看生成任务，未重复提交或重放关联保存。" : remaining ? `已核对 ${tasks.length} 个已接受任务；其余 ${remaining} 个未发出。再次生成会创建新的请求。` : layout === "workbench" ? "" : tasks.length === 1
        ? `任务已排队（${tasks[0].id.slice(0, 8)}），可在“生成任务”页查看进度。` : `已提交 ${tasks.length} 个生成任务，生成结果将保存为节点输出版本。`);
      void client.invalidateQueries({ queryKey: visualKeys.generationTasks }); refreshed();
    },
    onError: error => { if (!current()) return; rejected(error); notify(errorMessage(error)); verifyUnknown(error); refreshed(); void client.invalidateQueries({ queryKey: visualKeys.generationTasks }); },
  });
  const createBatchMutation = useMutation({
    mutationKey: ["visual-generation", "batch", key],
    retry: false,
    mutationFn: async (input: ImageGenerationBatchInput) => {
      const active = scope();
      if (holder.pending?.kind === "task") throw new Error("请先核对原生成请求，或明确另发新生成。");
      let fresh = false;
      if (!holder.pending) { holder.pending = { kind: "batch", input, intent: new GenerationRequestIntent(active, "batch", projectId, input), delivered: false, deliveryUnconfirmed: false }; fresh = true; }
      refreshed();
      const pending = holder.pending;
      const batch = fresh ? await pending.intent.send((body, id) => createGenerationBatch(projectId, body, id)) : await pending.intent.observe(getGenerationRequest<GenerationBatch>);
      active.check();
      if (!pending.delivered) { pending.delivered = true; try { await onBatchCreated?.(batch); } catch { pending.deliveryUnconfirmed = true; throw new Error("宫格任务已接受，但画布关联保存未确认；请核对原请求，不会重复生成。"); } }
      active.check();
      if (holder.pending === pending) holder.pending = undefined;
      return { batch, deliveryUnconfirmed: pending.deliveryUnconfirmed };
    },
    onSuccess: ({ batch, deliveryUnconfirmed }) => {
      if (!current()) return;
      notify(deliveryUnconfirmed ? "原宫格任务已确认接受，但画布关联保存仍未确认；请查看生成任务，未重复提交或重放关联保存。" : layout === "workbench" ? "" : `已提交 ${batch.grid_size} 张图片，${batch.grid_output === "nodes" ? "将自动排列到画布" : "完成后自动拼成大图"}。`);
      void client.invalidateQueries({ queryKey: visualKeys.generationBatches }); void client.invalidateQueries({ queryKey: visualKeys.generationTasks }); refreshed();
    },
    onError: error => { if (!current()) return; rejected(error); notify(errorMessage(error)); verifyUnknown(error); refreshed(); },
  });
  const busy = createMutation.isPending || createBatchMutation.isPending;
  const recoverPending = () => {
    if (!current() || busy) return;
    const pending = holder.pending;
    if (pending?.kind === "task") createMutation.mutate(pending.input);
    if (pending?.kind === "batch") createBatchMutation.mutate(pending.input);
  };
  const allowNewGeneration = () => {
    if (!current() || busy || !holder.pending) return;
    const ids = holder.pending.kind === "task" ? holder.pending.intent.requestIds : [holder.pending.intent.requestId];
    holder.pending = undefined;
    notify(`已允许另发新生成。原请求 ${ids.join("、")} 仍保留且可能继续执行；请再次点击生成以创建新请求。`); refreshed();
  };
  // A drawer may finish awaiting a canvas save after its scope has changed.
  // React Query's mutate function follows the observer, so bind it to this slot.
  return {
    createMutation: {
      isPending: createMutation.isPending,
      mutate: (input: GenerationSubmissionInput) => { if (current()) createMutation.mutate(input); },
    },
    createBatchMutation: {
      isPending: createBatchMutation.isPending,
      mutate: (input: ImageGenerationBatchInput) => { if (current()) createBatchMutation.mutate(input); },
    },
    requestPending: !!holder.pending,
    recoverPending,
    allowNewGeneration,
  };
}
