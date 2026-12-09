import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { apiErrorMessage } from "@platform/api/errors";
import { DesignCardPicker } from "../creative/DesignCardPicker";
import { listProjectCards, projectCardsKey, type Card } from "../creative/api";
import { resolveDesignImage } from "../creative/cardMedia";
import { outdatedDesignReferences, replaceOutdatedDesignReferences, type DesignReferenceIssue, type DesignReferenceReplacement } from "./designReferenceRecovery";
import type { useVisualCanvasController } from "./useVisualCanvasController";
import "./canvas-save-error.css";

type Controller = Pick<ReturnType<typeof useVisualCanvasController>,
  "projectId" | "client" | "nodes" | "readCanvas" | "replaceNodes" | "prepareCanvasForAgent" | "saveMessage" | "saveErrorCode" | "conflict">;

export function CanvasSaveError({ controller: c }: { controller: Controller }) {
  const [open, setOpen] = useState(false);
  const [choosing, setChoosing] = useState<DesignReferenceIssue>();
  const [choices, setChoices] = useState<Record<string, Card | null>>({});
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const recoverable = c.saveErrorCode === "design_card_changed";
  const cards = useQuery({ queryKey: projectCardsKey(c.projectId),
    queryFn: ({ signal }) => listProjectCards(c.projectId, signal),
    enabled: recoverable && open, refetchOnMount: "always", staleTime: 0 });
  if (!c.saveMessage) return null;
  const issues = outdatedDesignReferences(c.nodes, cards.data ?? []);
  const choose = (key: string, card: Card | null) => setChoices(old => ({ ...old, [key]: card }));
  const apply = async () => {
    setPending(true); setError("");
    try {
      const currentCards = await c.client.fetchQuery({ queryKey: projectCardsKey(c.projectId),
        queryFn: ({ signal }) => listProjectCards(c.projectId, signal), staleTime: 0 });
      const replacements: DesignReferenceReplacement[] = [];
      for (const issue of issues) {
        const selected = choices[issue.key];
        if (selected === undefined) throw new Error("请为每个过期引用选择采用图，或移除此引用。");
        if (selected === null) { replacements.push({ ...issue, replacement: null }); continue; }
        const card = currentCards.find(card => card.id === selected.id && !card.archived);
        if (!card?.adopted_asset_id || card.revision !== selected.revision) {
          setChoices({}); throw new Error("设定卡再次更新，请重新选择采用图；当前编辑已保留。");
        }
        const assetId = await resolveDesignImage(c.client, c.projectId, card);
        replacements.push({ ...issue, replacement: { asset_id: assetId, card_id: card.id, card_revision: card.revision, title: card.title } });
      }
      c.replaceNodes(nodes => replaceOutdatedDesignReferences(nodes, c.readCanvas().edges, replacements), true);
      await c.prepareCanvasForAgent();
      setOpen(false); setChoices({});
    } catch (failure) { setError(apiErrorMessage(failure)); }
    finally { setPending(false); }
  };
  return <div className="canvas-save-error canvas-reference-recovery" role="alert">
    <span>{c.saveErrorCode === "validation_error" && c.saveMessage.includes("VisualCanvasVideoGenerationDraft：/resolution：")
      ? "分辨率没能保存。请在「模型参数」里重新选一下。"
      : c.saveMessage}</span>
    {!recoverable && !c.saveErrorCode && !c.conflict && <button type="button" disabled={pending}
      onClick={async () => {
        setPending(true); setError("");
        try { await c.prepareCanvasForAgent(); }
        catch (failure) { setError(apiErrorMessage(failure)); }
        finally { setPending(false); }
      }}>{pending ? "正在保存…" : "重试保存"}</button>}
    {!recoverable && error && <span>{error}</span>}
    {recoverable && <button type="button" disabled={pending || Boolean(c.conflict)} aria-expanded={open}
      onClick={() => { setOpen(!open); setError(""); if (!open) void cards.refetch(); }}>重新选择采用图</button>}
    {recoverable && open && <div className="canvas-reference-recovery-content">
      <p>当前提示词和未保存的编辑已保留。请选择更新后的采用图，再保存这些引用。</p>
      {cards.isFetching ? <p role="status">正在读取最新设定卡…</p> : cards.isError ? <p>{apiErrorMessage(cards.error)}</p> : <>
        {issues.map(issue => <div key={issue.key} className="canvas-reference-recovery-row">
          <span>{issue.nodeTitle}：{issue.reference.title}</span>
          {issue.latest?.adopted_asset_id && !issue.latest.archived && <img width={72} height={72}
            src={`/v1/files/${issue.latest.adopted_asset_id}/thumbnail`} alt={`${issue.latest.title} 当前采用图`} />}
          {issue.latest?.adopted_asset_id && !issue.latest.archived && <button type="button" disabled={pending}
            onClick={() => choose(issue.key, issue.latest!)}>使用当前采用图</button>}
          <button type="button" disabled={pending} onClick={() => setChoosing(issue)}>选择其他设定卡</button>
          <button type="button" disabled={pending} onClick={() => choose(issue.key, null)}>移除此引用</button>
          {issue.key in choices && <small>{choices[issue.key]?.title ?? "将移除此引用"}</small>}
        </div>)}
        <button type="button" disabled={pending || Boolean(c.conflict) || issues.some(issue => !(issue.key in choices))}
          onClick={() => void apply()}>{pending ? "正在保存…" : "应用选择并保存"}</button>
      </>}
      {error && <p role="alert">{error}</p>}
    </div>}
    {choosing && <DesignCardPicker projectId={c.projectId} title="重新选择采用图" needsImage max={1}
      confirmLabel="采用此设定图" onClose={() => setChoosing(undefined)}
      onChoose={selected => { if (selected[0]) choose(choosing.key, selected[0]); setChoosing(undefined); }} />}
  </div>;
}
