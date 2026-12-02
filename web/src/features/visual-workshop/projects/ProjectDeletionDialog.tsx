import { useEffect, useId, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Trash2, X } from "lucide-react";
import { ApiError } from "@platform/api/client";
import { CustomSelect } from "@shared/ui/CustomSelect";
import {
  deleteVisualWorkshopProject, getProjectDeletionImpact,
  type ProjectDeletionImpact, type VisualWorkshopProject,
} from "@features/visual-workshop/api";
import { visualWorkshopQueryKeys } from "@features/visual-workshop/queryKeys";
import "./project-deletion.css";

type CardItem = ProjectDeletionImpact["cards"][number];
const kinds = { character: "角色", scene: "场景", prop: "道具", storyboard: "分镜" };

function Original({ original }: { original: NonNullable<CardItem["originals"]>[number] }) {
  const [failed, setFailed] = useState(false);
  const missing = !original.available || failed;
  return <div className="project-deletion-original">
    {missing ? <span role="status">原件不可用</span>
      : original.media_kind === "image" ? <a href={original.content_url} target="_blank" rel="noreferrer" aria-label="查看关联图片原件">
        <img src={original.content_url} alt="关联图片原件" onError={() => setFailed(true)} />
      </a>
      : original.media_kind === "audio" ? <audio controls preload="none" src={original.content_url} aria-label="关联语音原件" onError={() => setFailed(true)} />
      : original.media_kind === "video" ? <video controls preload="metadata" src={original.content_url} aria-label="关联视频原件" onError={() => setFailed(true)} />
      : <a href={original.content_url} target="_blank" rel="noreferrer">查看模型原件</a>}
  </div>;
}

export function ProjectDeletionDialog({ project, onCancel, onDeleted }: {
  project: VisualWorkshopProject;
  onCancel: () => void;
  onDeleted: (notice?: string) => void;
}) {
  const id = useId();
  const dialog = useRef<HTMLDivElement>(null);
  const cancel = useRef(onCancel);
  cancel.current = onCancel;
  const client = useQueryClient();
  const [deleting, setDeleting] = useState<Set<string>>(new Set());
  const [replacements, setReplacements] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
  const impact = useQuery({
    queryKey: ["visual-project-deletion", project.id],
    queryFn: ({ signal }) => getProjectDeletionImpact(project.id, signal),
    retry: false, refetchOnMount: "always", refetchOnWindowFocus: false,
  });
  useEffect(() => {
    setDeleting(new Set());
    setReplacements({});
  }, [impact.data?.confirmation]);
  const finish = (notice?: string) => {
    client.setQueryData<{ items: VisualWorkshopProject[] }>(visualWorkshopQueryKeys.projects,
      (current) => current ? { ...current, items: current.items.filter(item => item.id !== project.id) } : current);
    void client.invalidateQueries({ predicate: query => {
      const key = String(query.queryKey[0]);
      return key.startsWith("visual-") || key.includes("files") || key.includes("folders") || key.includes("assets");
    } });
    onDeleted(notice);
  };
  const mutation = useMutation({
    mutationFn: () => deleteVisualWorkshopProject(
      { ...project, revision: impact.data!.project_revision },
      { confirmation: impact.data!.confirmation, delete_card_ids: [...deleting], main_card_replacements: replacements }),
    onSuccess: () => finish(),
    onError: async (reason) => {
      if (reason instanceof ApiError && reason.problem.code === "project_deletion_committed_pending") {
        finish("项目已删除，原件转存正在确认，可稍后在设定库查看。");
        return;
      }
      setError(reason instanceof Error ? reason.message : "删除失败，请重试。");
      if (reason instanceof ApiError && ["project_deletion_changed", "project_contents_changed", "revision_conflict"].includes(String(reason.problem.code))) {
        setDeleting(new Set());
        setReplacements({});
        await impact.refetch();
      }
    },
  });
  const pending = useRef(false);
  pending.current = mutation.isPending;
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    const element = dialog.current;
    element?.querySelector<HTMLButtonElement>("button")?.focus();
    const keyboard = (event: KeyboardEvent) => {
      if (event.defaultPrevented) return;
      if (event.key === "Escape" && !pending.current) cancel.current();
      if (event.key !== "Tab" || !element) return;
      const controls = Array.from(element.querySelectorAll<HTMLElement>(
        'button:not(:disabled), input:not(:disabled), select:not(:disabled), a[href], audio[controls], video[controls]',
      ));
      const first = controls[0], last = controls.at(-1);
      if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus(); }
      else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus(); }
    };
    document.addEventListener("keydown", keyboard);
    return () => { document.removeEventListener("keydown", keyboard); previous?.focus(); };
  }, []);
  const items = impact.data?.cards ?? [];
  const scoped = items.filter(item => item.in_scope);
  const successors = items.filter(item => deleting.has(item.card.id) &&
    items.some(child => child.card.parent_id === item.card.id && !deleting.has(child.card.id)));
  const valid = successors.every(item => {
    const next = items.find(child => child.card.id === replacements[item.card.id]);
    return next && next.card.parent_id === item.card.id && !deleting.has(next.card.id) &&
      !next.card.archived && Boolean(next.card.adopted_asset_id);
  });
  const selectDeleting = (next: Set<string>) => {
    setDeleting(next);
    // Never retain a hidden or now-deleted successor in the submitted request.
    setReplacements(current => Object.fromEntries(Object.entries(current).filter(([old, replacement]) =>
      next.has(old) && !next.has(replacement) && items.some(item => item.card.parent_id === old && !next.has(item.card.id)))));
  };
  return <div className="workshop-dialog-backdrop project-deletion-backdrop">
    <div ref={dialog} className="workshop-dialog project-deletion-dialog" role="dialog" aria-modal="true"
      aria-labelledby={`${id}-title`} aria-describedby={`${id}-description`}>
      <header><div><span>删除项目</span><h2 id={`${id}-title`}>删除“{project.title}”？</h2></div>
        <button type="button" aria-label="关闭" disabled={mutation.isPending} onClick={onCancel}><X aria-hidden /></button></header>
      <div className="project-deletion-body" aria-busy={impact.isFetching}>
        <p id={`${id}-description`}>{scoped.length
          ? "选择要保留的设定卡。保留卡所需原件将转存到文件库，取消保留会删除整张卡。项目其余私有素材和文件夹将一并删除。"
          : "删除项目时会一并删除项目私有素材和文件夹；其他项目的引用与保留的原件不会受到影响。"}</p>
        {impact.isFetching ? <p role="status">正在读取关联卡片和原件…</p>
          : impact.isError ? <div role="alert"><p>关联内容读取失败，请重试后再确认删除。</p>
            <button type="button" onClick={() => void impact.refetch()}>重新加载</button></div>
          : scoped.length > 0 ? <>
            <div className="project-deletion-toolbar"><strong>关联设定卡（{scoped.length}）</strong><div>
              <button type="button" disabled={mutation.isPending} onClick={() => selectDeleting(new Set())}>全部保留</button>
              <button type="button" disabled={mutation.isPending} onClick={() => selectDeleting(new Set(scoped.filter(item => !item.used_by.length).map(item => item.card.id)))}>全部不保留</button>
            </div></div>
            <div className="project-deletion-cards">{items.map(item => <article key={item.card.id} className="project-deletion-card">
              <label className="project-deletion-choice"><input type="checkbox" checked={!deleting.has(item.card.id)}
                disabled={mutation.isPending || !item.in_scope || item.used_by.length > 0}
                onChange={event => { const next = new Set(deleting); if (event.target.checked) next.delete(item.card.id); else next.add(item.card.id); selectDeleting(next); }} />
                <span><strong>{item.card.title}</strong><small>{kinds[item.card.kind]} · {item.card.parent_id ? "变体" : "主卡"}
                  {item.card.parent_id ? `（主卡：${items.find(parent => parent.card.id === item.card.parent_id)?.card.title ?? "未知"}）` : ""}
                  {!item.in_scope ? " · 仅作关系展示，保留" : ""}</small></span>
                <span className={deleting.has(item.card.id) ? "project-deletion-remove" : ""}>{deleting.has(item.card.id) ? "删除" : "保留"}</span>
              </label>
              {item.used_by.length > 0 && <p className="project-deletion-protected">必须保留：被{item.used_by.map(use => `“${use.title}”`).join("、")}使用</p>}
              {(item.originals ?? []).length > 0 && <div className="project-deletion-originals">{(item.originals ?? []).map(original => <Original key={original.id} original={original} />)}</div>}
            </article>)}</div>
            {successors.map(item => {
              const candidates = items.filter(child => child.card.parent_id === item.card.id && !deleting.has(child.card.id) && !child.card.archived && child.card.adopted_asset_id);
              return <label key={item.card.id} className="project-deletion-successor">为“{item.card.title}”选择新主卡
                <CustomSelect ariaLabel={`为“${item.card.title}”选择新主卡`} disabled={mutation.isPending || !candidates.length}
                  value={replacements[item.card.id] ?? ""} onChange={value => setReplacements(current => ({ ...current, [item.card.id]: value }))}
                  options={[{ value: "", label: "请选择保留变体" }, ...candidates.map(child => ({ value: child.card.id, label: child.card.title }))]} />
                <small>{candidates.length ? "其余保留变体将转挂到新主卡，各卡自身内容保留。" : "没有已有采用图、未归档的保留变体，请保留原主卡。"}</small>
              </label>;
            })}
          </> : null}
        {error && <p className="project-deletion-error" role="alert">{error}</p>}
      </div>
      <footer className="project-deletion-footer">
        <span aria-live="polite">{scoped.length > 0 ? `保留 ${scoped.length - deleting.size} 张 · 删除 ${deleting.size} 张` : ""}</span>
        <div className="workshop-dialog-actions"><button type="button" disabled={mutation.isPending} onClick={onCancel}>取消</button>
          <button type="button" className="danger" disabled={mutation.isPending || impact.isFetching || impact.isError || !impact.data || !valid}
            onClick={() => { setError(""); mutation.mutate(); }}><Trash2 aria-hidden />{mutation.isPending ? "正在删除…" : "确认删除"}</button></div>
      </footer>
    </div>
  </div>;
}
