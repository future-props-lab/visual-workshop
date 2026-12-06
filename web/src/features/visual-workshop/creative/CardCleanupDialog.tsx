import { useAccountId } from "@platform/auth/AccountAccess";
import { savePendingDeletion, forgetPendingDeletion } from "./pendingCardDeletions";
import { useEffect, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import { apiErrorMessage } from "@platform/api/errors";
import { CustomSelect } from "@shared/ui/CustomSelect";
import { useBackdropDismiss } from "@shared/ui/useBackdropDismiss";
import type { Card } from "./api";
import { cleanupKey, deleteCards, deletionImpact, getCleanup, retryCleanup, type CardCleanup, type CardDeletionInput } from "./cardManagementApi";
import "./card-cleanup.css";

export function CardCleanupDialog({ cards, requestId, pendingInput, onClose, onDeleted }: {
  cards?: Card[]; requestId?: string; pendingInput?: CardDeletionInput; onClose: () => void; onDeleted: (result: CardCleanup) => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const client = useQueryClient();
  const owner = useAccountId();
  const ids = (cards ?? []).map(card => card.id);
  const [forceUnlink, setForceUnlink] = useState(false);
  const selectionInitialized = useRef(false);
  const preview = useQuery({ queryKey: ["visual-card-deletion-impact", ids, forceUnlink],
    queryFn: () => deletionImpact(ids, forceUnlink), enabled: !requestId && !pendingInput, retry: false, staleTime: 0, refetchOnWindowFocus: false });
  const recovery = useQuery({ queryKey: [...cleanupKey, requestId], queryFn: () => getCleanup(requestId!), enabled: !!requestId, retry: false });
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [replacements, setReplacements] = useState<Record<string, string>>({});
  const [withFiles, setWithFiles] = useState(false);
  const [result, setResult] = useState<CardCleanup>();
  const [busy, setBusy] = useState(false);
  const working = useRef(false);
  const [error, setError] = useState("");
  // An uncertain request keeps its exact ID and payload for a safe retry.
  const pending = useRef<CardDeletionInput | undefined>(pendingInput);
  const [uncertain, setUncertain] = useState(!!pendingInput);
  useEffect(() => {
    if (preview.data) {
      const allowed = new Set(preview.data.cards.filter(item => item.in_scope && !item.blocked_reason).map(item => item.card.id));
      const first = !selectionInitialized.current;
      selectionInitialized.current = true;
      setSelected(current => first ? allowed : new Set([...current].filter(id => allowed.has(id))));
      setReplacements({});
      if (first || preview.data.files_error) setWithFiles(false);
    }
  }, [preview.data]);
  useEffect(() => {
    const opener = document.activeElement;
    dialog.current?.showModal();
    return () => { dialog.current?.close(); if (opener instanceof HTMLElement && opener.isConnected) opener.focus(); };
  }, []);
  const close = () => { if (!working.current) onClose(); };
  const backdrop = useBackdropDismiss(close);
  const report = result ?? recovery.data;
  useEffect(() => {
    if (report) {
      forgetPendingDeletion(owner, report.request_id);
      pending.current = undefined;
      setUncertain(false);
    }
  }, [owner, report]);
  const items = preview.data?.cards ?? [];
  const needed = items.filter(item => selected.has(item.card.id) && items.some(child => !selected.has(child.card.id) && child.card.parent_id === item.card.id));
  const eligible = (parent: string) => items.filter(item => !selected.has(item.card.id) && item.card.parent_id === parent && !item.card.archived && item.card.adopted_asset_id && item.card.media_projects?.[item.card.adopted_asset_id] !== undefined);
  const valid = selected.size > 0 && [...selected].every(id => items.some(item => item.card.id === id && item.in_scope && !item.blocked_reason)) && needed.every(item => eligible(item.card.id).some(child => child.card.id === replacements[item.card.id]));

  async function run(action: () => Promise<CardCleanup>) {
    if (working.current) return;
    working.current = true; setBusy(true); setError("");
    try {
      const next = await action(); setResult(next); onDeleted(next);
      forgetPendingDeletion(owner, next.request_id);
      setUncertain(false); pending.current = undefined;
      void client.invalidateQueries({ queryKey: cleanupKey });
    } catch (failure) {
      setError(apiErrorMessage(failure));
      const status = (failure as { status?: number }).status;
      // Authorization can expire after the source commit. Keep the original
      // request until its receipt can be read with renewed authority.
      if (!status || status >= 500 || [401, 403, 408, 429].includes(status)) { setUncertain(true); }
      else {
        if (pending.current) forgetPendingDeletion(owner, pending.current.request_id);
        pending.current = undefined; setUncertain(false);
        if (!pendingInput && (status === 409 || status === 404)) { setSelected(new Set()); setReplacements({}); await preview.refetch(); }
      }
    } finally { working.current = false; setBusy(false); }
  }
  function submit() {
    if (pending.current) { void run(() => deleteCards(pending.current!)); return; }
    if (!preview.data || !valid) return;
    const input = pending.current ?? {
      request_id: crypto.randomUUID(), confirmation: preview.data.confirmation,
      card_ids: [...selected], preview_card_ids: ids,
      main_card_replacements: Object.fromEntries(needed.map(item => [item.card.id, replacements[item.card.id]!])),
      force_unlink: forceUnlink,
      delete_files: withFiles,
      file_revisions: Object.fromEntries(preview.data.files.map(file => [file.id, file.revision])),
    };
    pending.current = input;
    savePendingDeletion(owner, input);
    void run(() => deleteCards(input));
  }
  return <dialog ref={dialog} {...backdrop} className="creative-dialog card-cleanup-dialog" aria-label={report ? "卡片清理结果" : "彻底删除设定卡"}
    onCancel={event => { event.preventDefault(); close(); }}>
    <header><h2>{report ? "卡片清理结果" : "彻底删除设定卡"}</h2><button type="button" className="creative-quiet" aria-label="关闭清理窗口" disabled={busy} onClick={close}><X size={18} /></button></header>
    <div className="card-cleanup-body" aria-busy={busy || preview.isFetching || recovery.isFetching}>
      {report ? <>
        <p role="status">已删除 {report.deleted_card_ids.length} 张卡片。{report.changed_cards.length > 0 && `已调整 ${report.changed_cards.length} 张保留卡的主卡关系。`}</p>
        {(report.detached_documents?.length ?? 0) > 0 && <>
          <p>已解除 {new Set(report.detached_documents!.map(item => item.project_id)).size} 个项目中的卡片关联。</p>
          <ul>{report.detached_documents!.map(item => <li key={`${item.kind}:${item.document_id}`}>“{item.project_title}” · {item.kind} · 解除 {item.detached_references} 处引用</li>)}</ul>
        </>}
        {(report.pending_reference_updates ?? 0) > 0 && <p role="status">项目修改已保存，仍有 {report.pending_reference_updates} 项素材引用同步待确认，可使用原清理记录重试。</p>}
        {report.files.length === 0 ? <p>关联文件已保留。</p> : <>
          <p>文件：已删除 {report.files.filter(file => file.status === "deleted").length} 份 · 已保留 {report.files.filter(file => file.status === "skipped").length} 份 · 待重试 {report.files.filter(file => file.status === "pending").length} 份</p>
          <ul className="card-cleanup-files">{report.files.map(file => <li key={file.id}><strong>{file.title || "关联文件"}</strong><span>{file.status === "deleted" ? "已删除" : file.status === "pending" ? "等待确认，可重试" : `已保留：${file.reason}`}</span></li>)}</ul>
        </>}
      </> : pendingInput ? <p>上次删除结果尚未确认，将使用原请求核对并恢复。涉及 {pendingInput.card_ids.length} 张卡片。</p> : requestId ? <p>{recovery.isPending ? "正在读取清理进度…" : apiErrorMessage(recovery.error)}</p> : <>
        <p>删除后无法恢复。开启强制清理可自动解除项目对卡片的引用，保留正文、节点和已生成内容。</p>
        <label className="card-cleanup-choice card-cleanup-force-option"><input type="checkbox" checked={forceUnlink} disabled={busy || uncertain || preview.isFetching}
          onChange={event => { setForceUnlink(event.target.checked); setReplacements({}); }} /><strong>强制清理：自动解除项目引用</strong></label>
        {forceUnlink && <p>请明确勾选要删除的卡片。项目设定和历史快照会保留，运行中的任务仍需先结束。</p>}
        {preview.isPending ? <p role="status">正在核对卡片、项目引用和关联文件…</p> : preview.error ? <p role="alert">{apiErrorMessage(preview.error)} <button onClick={() => void preview.refetch()}>重新加载</button></p> : <>
          <div className="card-cleanup-list">{items.map(item => <article key={item.card.id}>
            <label className="card-cleanup-choice"><input type="checkbox" checked={selected.has(item.card.id)} disabled={!item.in_scope || !!item.blocked_reason || busy || uncertain}
              onChange={event => { const next = new Set(selected); if (event.target.checked) next.add(item.card.id); else next.delete(item.card.id); setSelected(next); setReplacements({}); }} />
              <strong>{item.card.title}</strong><span>{!item.in_scope ? "保留变体／主卡" : item.blocked_reason ? item.can_force_unlink ? "被引用，可强制清理" : "必须保留" : selected.has(item.card.id) ? "删除" : "保留"}</span></label>
            {item.in_scope && item.blocked_reason && <p>{item.blocked_reason}</p>}
            {forceUnlink && selected.has(item.card.id) && item.uses.length > 0 && <p>将解除以下项目引用后删除卡片。</p>}
            {item.uses.length > 0 && <ul>{item.uses.map((use, index) => <li key={index}>“{use.project_title}” · {use.location}</li>)}</ul>}
          </article>)}</div>
          {needed.map(item => <label className="card-cleanup-successor" key={item.card.id}>为“{item.card.title}”选择新主卡
            <CustomSelect ariaLabel={`为${item.card.title}选择新主卡`} value={replacements[item.card.id] ?? ""} disabled={busy || uncertain}
              options={[{ value: "", label: "请选择保留变体" }, ...eligible(item.card.id).map(child => ({ value: child.card.id, label: child.card.title }))]}
              onChange={value => setReplacements(current => ({ ...current, [item.card.id]: value }))} />
            {!eligible(item.card.id).length && <small>没有合格的保留变体。请先恢复一个已有采用图的变体，或同时删除全部变体。</small>}
          </label>)}
          <label className="card-cleanup-choice card-cleanup-file-option"><input type="checkbox" checked={withFiles} disabled={busy || uncertain || !!preview.data?.files_error} onChange={event => setWithFiles(event.target.checked)} /><strong>同时删除未被使用的关联文件</strong></label>
          <p>默认保留图片、语音和模型。勾选后会跳过其他卡片、项目、任务或历史仍使用的文件。</p>
          {preview.data?.files_error ? <p role="alert">{preview.data.files_error}；当前仍可只删除卡片。</p> : <details><summary>关联文件预览（{preview.data?.files.length ?? 0} 份）</summary><ul className="card-cleanup-files">{preview.data?.files.map(file => <li key={file.id}><strong>{file.title || "关联文件"}</strong><span>{file.status === "ready" ? "按最终删除选择再次核对" : file.reason || "文件已不存在"}</span></li>)}</ul></details>}
        </>}
      </>}
      {uncertain && <p role="alert">删除结果尚未确认。重试将核对同一请求；关闭后也可在设定库查看未完成的文件清理。</p>}
      {error && <p role="alert">{error}</p>}
    </div>
    <footer><span>{!report && !requestId ? `已选 ${selected.size} 张卡片` : ""}</span><div>
      <button type="button" className="creative-quiet" disabled={busy} onClick={close}>{report ? "完成" : "取消"}</button>
      {report ? (report.files.some(file => file.status === "pending") || (report.pending_reference_updates ?? 0) > 0) && <button type="button" className="creative-primary" disabled={busy} onClick={() => void run(() => retryCleanup(report.request_id))}>{busy ? "正在确认…" : (report.pending_reference_updates ?? 0) > 0 ? "重试引用同步" : "重试文件清理"}</button> : (!requestId || !!pendingInput) && <button type="button" className="creative-primary card-cleanup-danger" disabled={busy || preview.isFetching || (!valid && !uncertain) || (!preview.data && !pendingInput)} onClick={submit}>{busy ? "正在删除…" : uncertain ? "核对并重试" : forceUnlink ? "解除引用并彻底删除" : "确认彻底删除"}</button>}
    </div></footer>
  </dialog>;
}
