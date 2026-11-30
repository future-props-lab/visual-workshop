import type { BoardController } from "./boardTypes";
import type { VisualCanvasNode, VisualNodeOutput } from "../api";
import { useOutputInputEditor } from "./useOutputInputEditor";
import { useEffect } from "react";
import type { Card, CardKind } from "../creative/api";
import { CanvasNodeInspector } from "../canvas/CanvasNodeInspector";
import { InputReferences } from "./InputReferences";
import { TextWorkbench } from "./TextWorkbench";

/** Board-owned context and the shared node editor use explicit Canvas ports. */
export function BoardNodeEditor({
  controller: c,
  node,
  legacyKind,
  pending,
  onLegacyPick,
  onLegacyCreate,
  card,
  onCardHandled,
  generating,
  preview,
  onReturnToDraft,
}: {
  controller: BoardController;
  node: VisualCanvasNode;
  legacyKind?: CardKind;
  pending: boolean;
  onLegacyPick: () => void;
  onLegacyCreate: () => void;
  card?: Card;
  onCardHandled: () => void;
  generating: boolean;
  preview?: VisualNodeOutput;
  onReturnToDraft?: () => void;
}) {
  const input = useOutputInputEditor(c, node, preview);
  useEffect(() => c.registerNodeInputPreparation(node.id, input.prepare), [c.registerNodeInputPreparation, node.id, input.prepare]);
  const active = node.kind !== "text" ? node.generation_draft?.prompt_versions?.find(item => item.id === node.generation_draft?.active_prompt_version_id) : undefined;
  return (
    <>
      {input.historical && <p className="board-muted" role="status">
        输出 v{preview!.version} 的输入 · 修改时自动派生新版本
        <button type="button" onClick={onReturnToDraft}>返回当前草稿</button>
      </p>}
      {input.historical && preview?.input_revision?.status === "recovered" && <p className="board-muted" role="status">
        提示词与素材已从原任务恢复；原任务未指定的选项使用编辑器默认值。
      </p>}
      {!input.historical && active?.derived_from_output_version && <p className="board-muted" role="status">基于输出 v{active.derived_from_output_version} 修改</p>}
      {input.error && <p role="alert">{input.error}</p>}
      {input.blocked && <p role="status">已保留 20 个可编辑输入版本。请返回当前草稿整理版本后再编辑历史输入。</p>}
      {(node.kind === "text" || (legacyKind && node.kind === "image")) && (
        <div className="board-generation-context">
          {legacyKind && node.kind === "image" && (
            <div className="board-material-mode" aria-label="旧素材设定卡关联">
              <button type="button" disabled={pending} onClick={onLegacyPick}>
                {node.design_card_id ? "更换关联卡" : "关联已有卡"}
              </button>
              <button type="button" disabled={pending} onClick={onLegacyCreate}>
                用此图创建设定卡
              </button>
            </div>
          )}
          {node.kind === "text" && (
            <InputReferences controller={c} nodeId={node.id} />
          )}
        </div>
      )}
      {node.kind === "text" ? (
        <TextWorkbench controller={c} node={node} />
      ) : (
        <fieldset className="board-bound-input-editor" disabled={input.blocked || Boolean(c.conflict)}>
        <CanvasNodeInspector
          key={input.editorKey}
          referenceContext={{
            replaceNodeInput: input.replaceInput,
            projectCardIds: c.projectCardIds,
            registerReferenceImage: c.registerReferenceImage,
            collectCard: (card) =>
              c.replaceProjectCardIds([
                ...new Set([...c.readCanvas().projectCardIds, card.id]),
              ]),
            nodes: c.nodes,
            edges: input.edges,
            replaceEdges: input.replaceEdges,
            removeEdge: input.removeEdge,
          }}
          designReferenceRequest={
            card ? { card, handled: onCardHandled } : undefined
          }
          generating={generating}
          projectId={c.projectId}
          node={input.node as Exclude<VisualCanvasNode, {kind: "text"}>}
          onClose={() => undefined}
          onPatch={(patch, immediate) => input.patch(node.id, patch, immediate)}
          onPrepareCanvas={input.prepare}
          onTaskLinked={(id) => c.linkGenerationTask(node.id, id)}
          onBatchCreated={async () => {
            await c.canvasQuery.refetch();
          }}
          embedded
          generationLayout="workbench"
        />
        </fieldset>
      )}
    </>
  );
}
