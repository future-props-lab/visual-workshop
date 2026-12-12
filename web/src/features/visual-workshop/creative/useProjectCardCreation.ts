import { useLayoutEffect, useMemo, useRef } from "react";
import { apiErrorMessage } from "@platform/api/errors";
import type { VisualCanvasNode } from "../api";
import type { useVisualCanvasController } from "../canvas/useVisualCanvasController";
import type { Card, CardKind } from "./api";
import { useCardCreationOperations } from "./useCardCreationOperations";

type ProjectCards = Pick<
  ReturnType<typeof useVisualCanvasController>,
  | "projectId"
  | "canvasReady"
  | "conflict"
  | "readCanvas"
  | "replaceProjectCardIds"
>;
const labels = { character: "人设", scene: "场景", prop: "道具" };

export function useProjectCardCreation(
  controller: ProjectCards,
  report: (message: string) => void,
  open: (card: Card) => void,
) {
  const { run, busy, scope } = useCardCreationOperations(
    controller.projectId,
    report,
  );
  const unlinked = useMemo(() => new Map<string, Card>(), [scope]);
  const latest = useRef(controller);
  useLayoutEffect(() => {
    latest.current = controller;
  });

  function add(
    kind: CardKind,
    node?: Extract<VisualCanvasNode, { kind: "image" }>,
  ) {
    return run(async (create, current) => {
      if (
        !latest.current.canvasReady ||
        latest.current.conflict ||
        !controller.projectId
      )
        return;
      const value = node
        ? { kind, title: node.title, adopted_asset_id: node.asset_id }
        : { kind, title: `新建${labels[kind]}卡` };
      const key = JSON.stringify([node?.id, value]);
      const card = unlinked.get(key) ?? (await create(value, node?.id));
      if (!current()) return;
      // replaceProjectCardIds mutates the local draft before the revision check.
      // A visible local ID is not proof that the association was persisted.
      unlinked.set(key, card);
      const c = latest.current;
      const canvas = c.readCanvas();
      if (!c.canvasReady || c.conflict || canvas.conflict)
        throw new Error("设定卡已创建，请先处理画布状态后再添加到项目。");
      if (node) {
        const source = canvas.nodes.find((item) => item.id === node.id);
        if (
          source?.kind !== "image" ||
          source.asset_id !== node.asset_id ||
          source.category_id !== node.category_id ||
          source.title !== node.title ||
          (source.design_card_id && source.design_card_id !== card.id)
        )
          throw new Error("设定卡已创建，原素材已更改，请从设定库手动添加。");
      }
      try {
        await c.replaceProjectCardIds(
          [...new Set([...canvas.projectCardIds, card.id])],
          node ? { nodeId: node.id, cardId: card.id } : undefined,
        );
      } catch (failure) {
        throw new Error(
          `设定卡已创建，添加到项目失败：${apiErrorMessage(failure)}。再次点击仅重试添加。`,
        );
      }
      if (!current()) return;
      unlinked.delete(key);
      if (!node) open(card);
    });
  }
  return { add, busy };
}
