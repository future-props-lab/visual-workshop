import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ConfirmDialog } from "@shared/ui/ConfirmDialog";
import { getOutputInputCandidates, bindOutputInput, getNodeOutput, type VisualCanvasDocument, type VisualNodeOutput } from "../api";
import type { BoardController } from "./boardTypes";
import { OutputPreview } from "./OutputPreview";

export function OutputInputRecoveryDialog({ controller, output, onClose, onBound }: {
  controller: BoardController;
  output: VisualNodeOutput;
  onClose: () => void;
  onBound: (canvas: VisualCanvasDocument, output: VisualNodeOutput) => Promise<void>;
}) {
  const [taskId, setTaskId] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const candidates = useQuery({
    queryKey: ["visual-output-input-candidates", controller.projectId, output.node_id, output.id],
    queryFn: () => getOutputInputCandidates(controller.projectId, output.node_id, output.id),
  });
  const selected = candidates.data?.items.find(item => item.generation_task_id === taskId);
  const refs = selected?.input_revision.references;
  return <ConfirmDialog open title={`恢复输出 v${output.version} 的输入`} tone="primary"
    confirmLabel="绑定并切换输入" pending={pending} confirmDisabled={!selected}
    onCancel={onClose}
    description={<div className="output-input-recovery">
      <p>选择确实生成了此输出的原任务。绑定后会恢复该任务的提示词与素材，当前工作草稿保留。</p>
      {candidates.isPending && <p role="status">正在查找这个镜头的原任务…</p>}
      {candidates.isError && <p role="alert">原任务加载失败。<button type="button" onClick={() => void candidates.refetch()}>重试</button></p>}
      {candidates.data?.items.length === 0 && <p>没有找到可恢复的原任务，不能用当前输入冒充历史记录。</p>}
      <fieldset aria-label="选择原生成任务" disabled={pending}>
        {candidates.data?.items.map(item => <label key={item.generation_task_id}>
          <input type="radio" name="output-input-task" value={item.generation_task_id} checked={taskId === item.generation_task_id}
            onChange={() => setTaskId(item.generation_task_id)} />
          <span>{item.input_revision.prompt_version_name ?? "任务提交输入"} · {new Date(item.created_at).toLocaleString("zh-CN")}</span>
        </label>)}
      </fieldset>
      {selected && <>
        <div className="output-input-recovery-media" aria-label="原任务引用素材">
          {[...(refs?.reference_asset_ids ?? []), ...(refs?.reference_asset_id ? [refs.reference_asset_id] : []), refs?.first_frame_asset_id, refs?.last_frame_asset_id].filter((id): id is string => Boolean(id)).map(id => <OutputPreview key={id} kind="image" assetId={id} compact />)}
          {(refs?.video_asset_ids ?? []).map(id => <OutputPreview key={id} kind="video" assetId={id} compact />)}
          {(refs?.audio_asset_ids ?? []).map(id => <OutputPreview key={id} kind="audio" assetId={id} compact />)}
        </div>
        <pre aria-label="原任务提示词">{String(selected.input_revision.draft?.prompt ?? selected.input_revision.submitted_prompt ?? "")}</pre>
      </>}
      {error && <p role="alert">{error}</p>}
    </div>}
    onConfirm={async () => {
      if (!selected || pending) return;
      setPending(true); setError("");
      try {
        const revision = await controller.prepareCanvasForAgent();
        const updated = await bindOutputInput(controller.projectId, output.node_id, output.id, taskId, revision);
        const bound = await getNodeOutput(controller.projectId, output.node_id, output.id);
        await onBound(updated, bound);
        onClose();
      } catch (reason) { setError(reason instanceof Error ? reason.message : "输入恢复失败"); }
      finally { setPending(false); }
    }} />;
}
