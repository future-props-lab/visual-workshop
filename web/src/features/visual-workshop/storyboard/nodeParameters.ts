import type { VisualCanvasNode } from "../api";
import type { Shot } from "./api";

/** Generation configuration is read live; historical shot.duration is not used. */
export function nodeParameters(shot: Shot, nodes: VisualCanvasNode[]) {
  const node = nodes.find((n) => n.id === shot.video_node_id);
  const draft = node?.kind === "video" ? node.generation_draft : undefined;
  const duration = draft?.duration;
  return {
    node,
    draft,
    duration,
    label: !shot.video_node_id
      ? "未绑定生成节点"
      : !node
        ? "原生成节点已删除"
        : !draft
          ? "节点尚未配置"
          : duration === -1
            ? "自动时长"
            : duration && duration > 0
              ? `${duration}秒`
              : "时长未知",
  };
}
export function configuredDurationLabel(
  shots: Shot[],
  nodes: VisualCanvasNode[],
) {
  const unique = shots.filter(
    (s, i) =>
      !s.video_node_id ||
      shots.findIndex((other) => other.video_node_id === s.video_node_id) === i,
  );
  const params = unique.map((s) => nodeParameters(s, nodes));
  const known = params.filter((p) => p.duration != null && p.duration > 0);
  const total = known.reduce((sum, p) => sum + p.duration!, 0);
  return `${total}秒已配置${known.length < params.length ? ` · ${params.length - known.length}项待确定` : ""}`;
}
