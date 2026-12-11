import { LoadingState } from "@shared/ui/LoadingState";
import { useTransferProgress } from "@platform/api/useTransferProgress";
import { TransferFeedback } from "@shared/ui/TransferFeedback";
import {
  CancelQueuedTasks,
  CancelQueuedBatch,
} from "../generation/CancelQueuedTasks";
import { useRef, useState, type ReactNode } from "react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Check, Clock3, Eye, Trash2, Upload } from "lucide-react";
import { ConfirmDialog } from "@shared/ui/ConfirmDialog";
import {
  getNodeOutputs,
  getNodeOutput,
  deleteNodeOutput,
  selectNodeFinalOutput,
  uploadNodeOutput,
  type VisualCanvasDocument,
  type VisualNodeOutput,
  type GenerationTask,
  type GenerationBatch,
} from "../api";
import {
  latestNodeGenerationTask,
  nodeGenerationActivity,
} from "../generation/generationActivityModel";
import { GenerationActivity } from "../generation/GenerationActivity";
import { GenerationFailure } from "../generation/GenerationFailure";
import { visualWorkshopQueryKeys } from "../queryKeys";
import { VideoOutputPreview } from "./VideoOutputPreview";
import { checkFileAvailability } from "@features/files/api";
import { canConnectCanvasNodes } from "../canvas/canvasGraph";
import { outputInputDraft } from "./useOutputInputEditor";
import { hasReplayableInput } from "../generation/inputVersions";
import { OutputInputRecoveryDialog } from "./OutputInputRecoveryDialog";
import { OutputPreview } from "./OutputPreview";
import type { BoardController } from "./boardTypes";

export function OutputHistory({
  controller,
  nodeId,
  preview,
  onPreview,
  tasks = [],
  batches = [],
  properties,
}: {
  properties?: ReactNode;
  controller: BoardController;
  nodeId: string;
  preview?: VisualNodeOutput;
  onPreview: (version?: VisualNodeOutput) => void;
  tasks?: GenerationTask[];
  batches?: GenerationBatch[];
}) {
  const { run: runTransfer, progress: activeTransferProgress } =
    useTransferProgress();

  const node = controller.nodes.find((node) => node.id === nodeId)!;
  const activity = nodeGenerationActivity(node, tasks, batches);
  const latestTask = latestNodeGenerationTask(node, tasks);
  const uploadInput = useRef<HTMLInputElement>(null);
  const [previewBackground, setPreviewBackground] = useState("#000000");
  const [detailTab, setDetailTab] = useState("versions");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const [inputWarnings, setInputWarnings] = useState<Record<string, string[]>>({});
  const [deleteTarget, setDeleteTarget] = useState<VisualNodeOutput>();
  const [recoveryTarget, setRecoveryTarget] = useState<VisualNodeOutput>();
  const switching = useRef(false);
  const history = useInfiniteQuery({
    queryKey: visualWorkshopQueryKeys.nodeOutputs(controller.projectId, nodeId),
    initialPageParam: 1,
    queryFn: ({ pageParam }) =>
      getNodeOutputs(controller.projectId, nodeId, pageParam),
    getNextPageParam: (last, pages) =>
      pages.flatMap((page) => page.items).length < last.total
        ? pages.length + 1
        : undefined,
  });
  const items = history.data?.pages.flatMap((page) => page.items) ?? [];
  const final = useQuery({
    queryKey: visualWorkshopQueryKeys.nodeOutput(
      controller.projectId,
      nodeId,
      node.final_output_id ?? "",
    ),
    queryFn: () =>
      getNodeOutput(controller.projectId, nodeId, node.final_output_id!),
    enabled: !!node.final_output_id,
  });
  const staleInputs = (final.data?.input_snapshot ?? []).some((input) => {
    const edge = controller.edges.find((edge) => edge.id === input.edge_id);
    const source = controller.nodes.find((node) => node.id === input.node_id);
    const current =
      edge?.binding === "fixed" ? edge.output_id : source?.final_output_id;
    return !edge || current !== input.output_id;
  });
  const showing =
    (preview && preview.node_id === nodeId ? preview : undefined) ??
    final.data ??
    items.find((item) => item.id === node.final_output_id) ??
    items[0];
  // Output preview does not depend on replaying its historical inputs. Check
  // those separately, and keep the warnings attached to the inspected output.
  const inspectHistoricalInput = async (version: VisualNodeOutput) => {
    const input = version.input_revision;
    if (!input || !hasReplayableInput(input)) return;
    const warnings: string[] = [];
    const canvas = controller.readCanvas();
    const nodes = canvas.nodes.map(node => node.id === nodeId ? { ...node, generation_draft: outputInputDraft(node, version) } as typeof node : node);
    const incoming = input.references.incoming_edges ?? [];
    if (incoming.some(edge => edge.target_node_id !== nodeId || !nodes.some(node => node.id === edge.source_node_id)))
      warnings.push("历史输入引用的部分上游节点已不存在。");
    const graph = (canvas.edges ?? controller.edges).filter(edge => edge.target_node_id !== nodeId);
    for (const edge of incoming) {
      if (edge.target_node_id !== nodeId || !nodes.some(node => node.id === edge.source_node_id)) continue;
      if (graph.some(item => item.id === edge.id) || !canConnectCanvasNodes(nodes, graph, edge.source_node_id, nodeId)) {
        warnings.push("历史连线与当前画布冲突或形成依赖环。");
        break;
      }
      graph.push(edge);
    }
    if (graph.length > 2000) warnings.push("历史连线超过当前画布的数量限制。");
    const refs = input.references;
    const ids = new Set([
      refs.reference_asset_id, refs.first_frame_asset_id, refs.last_frame_asset_id,
      ...(refs.reference_asset_ids ?? []), ...(refs.audio_asset_ids ?? []), ...(refs.video_asset_ids ?? []),
      ...(refs.design_references ?? []).map(item => item.asset_id),
      ...(input.resolved_inputs ?? []).map(item => typeof item.asset_id === "string" ? item.asset_id : null),
    ].filter((id): id is string => Boolean(id)));
    const checks = await Promise.allSettled([
      ...[...ids].map(id => checkFileAvailability(id)),
      ...incoming.filter(edge => edge.output_id).map(edge => getNodeOutput(controller.projectId, edge.source_node_id, edge.output_id!)),
    ]);
    const unavailable = checks.filter(check => check.status === "rejected").length;
    if (unavailable) warnings.push(`${unavailable} 项历史素材或上游输出暂不可用，或未能核验。`);
    setInputWarnings(current => ({ ...current, [version.id]: warnings }));
  };
  const switchPreview = async (version?: VisualNodeOutput) => {
    if (switching.current) return;
    switching.current = true;
    setPending(true);
    setError("");
    try {
      await controller.prepareCanvasForAgent();
      if (version && !hasReplayableInput(version.input_revision)) {
        // Hot updates preserve React Query state. Re-read old cards so newly
        // recovered/bound inputs are available without refreshing the editor.
        try {
          version = await getNodeOutput(controller.projectId, nodeId, version.id);
          controller.client.setQueryData(visualWorkshopQueryKeys.nodeOutput(controller.projectId, nodeId, version.id), version);
          void history.refetch();
        } catch {
          setInputWarnings(current => ({ ...current, [version!.id]: ["历史输入记录暂时无法读取。"] }));
        }
      }
      // Fresh identity also restores the snapshot after editing the same output.
      onPreview(version ? structuredClone(version) : undefined);
      if (version) {
        const outputId = version.id;
        // Do not keep version buttons disabled while checking old references.
        void inspectHistoricalInput(version).catch(() => {
          setInputWarnings(current => ({ ...current, [outputId]: ["历史引用暂时无法核验。"] }));
        });
      }
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "输出版本切换失败");
    } finally { switching.current = false; setPending(false); }
  };
  const mutate = async (
    action: (revision: number) => Promise<VisualCanvasDocument>,
    prepareInputs = false,
  ) => {
    setPending(true);
    setError("");
    try {
      const revision = prepareInputs ? await controller.prepareNodeInput(nodeId) : await controller.prepareCanvasForAgent();
      const updated = await action(revision);
      controller.client.setQueryData(
        visualWorkshopQueryKeys.canvas(controller.projectId),
        updated,
      );
      await history.refetch();
      await controller.client.invalidateQueries({
        queryKey: visualWorkshopQueryKeys.nodeOutputsProject(
          controller.projectId,
        ),
      });
    } catch (error) {
      setError(error instanceof Error ? error.message : "操作失败");
    } finally {
      setPending(false);
    }
  };
  return (
    <section
      className={`board-output-panel${properties ? " has-properties" : ""}${activity ? " is-generating" : ""}`}
      aria-label="节点输出历史"
    >
      <TransferFeedback progress={activeTransferProgress} />

      <div className="board-output-heading">
        <div>
          <h2>输出预览</h2>
          {(!activity || showing) && (
            <div
              className="board-preview-badges"
              aria-label={`当前预览 ${showing ? `v${showing.version}` : "—"} · 最终输出 ${node.final_version ? `v${node.final_version}` : "未设置"}`}
            >
              <span className="board-preview-badge">
                <Eye size={12} />
                正在预览 {showing ? `v${showing.version}` : "—"}
              </span>
              <span className="board-final-badge">
                <Check size={12} />
                最终输出{" "}
                {node.final_version ? `v${node.final_version}` : "未设置"}
              </span>
            </div>
          )}
        </div>
        {showing && showing.id !== node.final_output_id && (
          <button
            disabled={pending}
            onClick={() =>
              void mutate((revision) =>
                selectNodeFinalOutput(
                  controller.projectId,
                  nodeId,
                  showing.id,
                  revision,
                ),
              )
            }
          >
            设为最终输出
          </button>
        )}
      </div>
      {staleInputs && (
        <p className="board-muted" role="status">
          当前工作草稿的引用与最终输出使用的版本不同。
        </p>
      )}
      {preview && preview.kind !== "text" && !hasReplayableInput(preview.input_revision) && (
        <p className="board-muted" role="status">历史输入未完整记录；已切换输出预览，左侧输入未还原。
          {["uploaded", "legacy"].includes(preview.source) && <button type="button" disabled={pending} onClick={() => setRecoveryTarget(preview)}>关联原任务恢复输入</button>}
        </p>
      )}
      {!activity && (
        <GenerationFailure task={latestTask} previewVersion={showing?.version} />
      )}
      {node.kind === "video" && !(activity && !showing && !node.asset_id) ? (
        <VideoOutputPreview
          key={`${nodeId}:${showing?.id ?? node.asset_id ?? "empty"}`}
          assetId={showing?.asset_id ?? node.asset_id}
          inspectionAssetId={showing?.inspection_asset_id}
          background={previewBackground}
          onBackgroundChange={setPreviewBackground}
        />
      ) : (
        <div className={`board-large-preview is-${node.kind}`}>
          {activity && !showing && node.kind !== "text" && !node.asset_id ? (
            <div
              className="board-generating-placeholder"
              aria-label="等待生成画面"
            >
              <Clock3 size={24} aria-hidden="true" />
              <span>等待生成画面</span>
            </div>
          ) : (
            <OutputPreview
              kind={node.kind}
              title={node.title}
              assetId={
                showing?.asset_id ??
                (node.kind !== "text" ? node.asset_id : undefined)
              }
              text={showing?.text}
            />
          )}
        </div>
      )}
      {activity && <GenerationActivity activity={activity} />}
      <CancelQueuedTasks
        key={nodeId}
        tasks={tasks.filter(
          (task) =>
            task.canvas_node_id === nodeId ||
            (node.kind !== "text" && task.id === node.generation_task_id) ||
            (node.kind === "image" &&
              batches.some(
                (batch) =>
                  batch.generation_node_id === nodeId &&
                  batch.child_task_ids.includes(task.id),
              )),
        )}
      />
      <CancelQueuedBatch
        batch={batches.find(
          (batch) =>
            batch.generation_node_id === nodeId &&
            batch.grid_output === "composite" &&
            (batch.status === "queued" || batch.status === "processing"),
        )}
      />
      {properties && (
        <div
          className="storyboard-detail-tabs"
          role="tablist"
          aria-label="镜头详情"
        >
          <button
            role="tab"
            id="shot-versions-tab"
            aria-selected={detailTab === "versions"}
            aria-controls="shot-versions"
            onClick={() => setDetailTab("versions")}
          >
            输出版本
          </button>
          <button
            role="tab"
            id="shot-properties-tab"
            aria-selected={detailTab === "properties"}
            aria-controls="shot-properties"
            onClick={() => setDetailTab("properties")}
          >
            镜头属性
          </button>
        </div>
      )}
      {properties && (
        <div
          id="shot-properties"
          role="tabpanel"
          aria-labelledby="shot-properties-tab"
          hidden={detailTab !== "properties"}
        >
          {properties}
        </div>
      )}
      <div
        id={properties ? "shot-versions" : undefined}
        role={properties ? "tabpanel" : undefined}
        aria-labelledby={properties ? "shot-versions-tab" : undefined}
        hidden={Boolean(properties) && detailTab !== "versions"}
      >
        <div className="board-output-heading">
          <h3>
            输出版本 <small>{history.data?.pages[0].total ?? 0}</small>
          </h3>
          {node.kind !== "text" && (
            <div>
              <button
                className="board-upload"
                disabled={pending}
                onClick={() => uploadInput.current?.click()}
              >
                <Upload size={15} />{" "}
                {pending ? (
                  <LoadingState variant="inline" label="正在处理…" />
                ) : (
                  "上传版本"
                )}
              </button>
              <input
                ref={uploadInput}
                hidden
                type="file"
                disabled={pending}
                aria-label="上传输出版本"
                accept={
                  node.kind === "video"
                    ? "video/*,image/gif,.gif"
                    : `${node.kind}/*`
                }
                onChange={(event) => {
                  const file = event.currentTarget.files?.[0];
                  event.currentTarget.value = "";
                  if (file)
                    void mutate((revision) =>
                      runTransfer((onProgress) =>
                        uploadNodeOutput(
                          controller.projectId,
                          nodeId,
                          file,
                          revision,
                          { onProgress },
                        ),
                      ), true,
                    );
                }}
              />
            </div>
          )}
        </div>
        {node.kind === "video" && (
          <p className="board-muted">
            支持视频和 GIF；GIF 转为无声 MP4，并另存透明检查视频用于背景预览。
          </p>
        )}
        {error && !deleteTarget && <p role="alert">{error}</p>}
        {showing && inputWarnings[showing.id]?.length > 0 && (
          <p className="board-muted" role="status">
            {inputWarnings[showing.id].join(" ")} 仍可预览已有输出；重新生成前请检查并修复引用。
          </p>
        )}
        {history.isError && (
          <p role="alert">
            历史加载失败{" "}
            <button onClick={() => void history.refetch()}>重试</button>
          </p>
        )}
        <div className={`board-version-list is-${node.kind}`}>
          {items.map((item) => (
            <div key={item.id} className="board-version-entry">
              <button
                aria-pressed={showing?.id === item.id}
                className={`board-version-select${showing?.id === item.id ? " is-preview" : ""}`}
                disabled={pending}
                onClick={() => void switchPreview(item)}
              >
                <div className="board-version-thumb">
                  <OutputPreview
                    kind={item.kind}
                    assetId={item.asset_id}
                    text={item.text}
                    compact
                  />
                </div>
                <span className="board-version-copy">
                  <strong>
                    v{item.version}{" "}
                    {item.id === node.final_output_id && <em>最终输出</em>}
                  </strong>
                  <small>{outputSource(item.source)}{item.kind !== "text" && (item.input_revision?.status === "recovered" ? " · 原任务恢复" : item.input_revision?.status === "complete" ? ` · ${item.source === "uploaded" ? "上传时绑定" : "已绑定输入"}` : " · 输入记录不完整")}</small>
                  {inputWarnings[item.id]?.length > 0 && <small>历史引用待核对</small>}
                </span>
              </button>
              {item.source === "uploaded" && (
                <button
                  className="board-version-delete"
                  aria-label={`删除上传版本 v${item.version}`}
                  disabled={pending}
                  onClick={() => {
                    setError("");
                    setDeleteTarget(item);
                  }}
                >
                  <Trash2 size={13} /><span className="sr-only">删除</span>
                </button>
              )}
            </div>
          ))}
        </div>
        {history.hasNextPage && (
          <button
            disabled={history.isFetchingNextPage}
            onClick={() => void history.fetchNextPage()}
          >
            加载更早版本
          </button>
        )}
        {showing && (
          <div className="board-version-details">
            <span>
              {outputSource(showing.source)} ·{" "}
              {new Date(showing.created_at).toLocaleString("zh-CN")}
            </span>
            {showing.id !== node.final_output_id && (
              <>
                <button disabled={pending} onClick={() => void switchPreview(final.data ?? items.find(item => item.id === node.final_output_id))}>
                  返回最终版本
                </button>
                <button
                  disabled={pending}
                  onClick={() => {
                    setError("");
                    setDeleteTarget(showing);
                  }}
                >
                  删除当前历史版本
                </button>
              </>
            )}
          </div>
        )}
        {!history.isLoading && !items.length && (
          <p className="board-muted">生成或上传素材后，版本将在这里保留。</p>
        )}
      </div>
      {recoveryTarget && <OutputInputRecoveryDialog controller={controller} output={recoveryTarget} onClose={() => setRecoveryTarget(undefined)}
        onBound={async (updated, output) => {
          controller.client.setQueryData(visualWorkshopQueryKeys.canvas(controller.projectId), updated);
          await history.refetch();
          await switchPreview(output);
        }} />}
      <ConfirmDialog
        open={!!deleteTarget}
        title={`删除输出版本 v${deleteTarget?.version ?? ""}`}
        description={
          <>
            <p>
              确认删除此版本？项目素材中的原文件仍会保留。被固定引用的版本需先解除引用。
              {deleteTarget?.id === node.final_output_id &&
                "此版本是最终输出，删除后将使用剩余的最新版本；没有剩余版本时清空输出。"}
            </p>
            {error && <p role="alert">{error}</p>}
          </>
        }
        confirmLabel="删除版本"
        pending={pending}
        onCancel={() => setDeleteTarget(undefined)}
        onConfirm={() => {
          if (!deleteTarget) return;
          return mutate(async (revision) => {
            const updated = await deleteNodeOutput(
              controller.projectId,
              nodeId,
              deleteTarget.id,
              revision,
            );
            if (showing?.id === deleteTarget.id) onPreview(undefined);
            setDeleteTarget(undefined);
            return updated;
          });
        }}
      />
    </section>
  );
}

function outputSource(source: VisualNodeOutput["source"]) {
  return source === "generated"
    ? "生成"
    : source === "text"
      ? "文本保存"
      : source === "uploaded"
        ? "上传"
        : "历史素材";
}
