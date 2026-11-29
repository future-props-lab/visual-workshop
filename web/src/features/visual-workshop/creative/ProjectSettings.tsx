import { useState, useRef, useEffect, useImperativeHandle, type Ref } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, ArrowUpRight, ChevronDown, ChevronRight, Link2, Plus, Search } from "lucide-react";
import { apiErrorMessage } from "@platform/api/errors";
import { SearchablePickerDialog } from "@shared/ui/SearchablePickerDialog";
import { useConfirmation } from "@shared/ui/useConfirmation";
import { BoardMenu } from "../board/BoardMenu";
import { AssetCards } from "./AssetCards";
import { listCards, cardsKey, getScript, scriptKey, type CardKind } from "./api";
import { listSettings, settingsKey, createSetting, updateSetting, associateSetting, settingImpact,
  settingLabels, type ProjectSetting } from "./projectSettingsApi";
import { SettingConfirmation } from "./SettingConfirmation";
import "./project-settings.css";

import { settingIcons } from "./settingIcons";
export function useProjectSettings(project: string) {
  return useQuery({ queryKey: settingsKey(project), queryFn: ({ signal }) => listSettings(project, signal) });
}
export async function refreshSettings(client: ReturnType<typeof useQueryClient>) {
  await Promise.all(["visual-project-settings", "visual-asset-cards", "visual-project-cards", "visual-script", "visual-workshop-canvas"]
    .map(key => client.invalidateQueries({ queryKey: [key] })));
}
export function ProjectSettingsDirectory({ project, selected, onOpen, disabled, readOnly }: {
  project: string; selected: string; onOpen: (id: string) => void; disabled: boolean; readOnly: boolean;
}) {
  const query = useProjectSettings(project);
  const [expanded, setExpanded] = useState<CardKind[]>(["character"]);
  const [search, setSearch] = useState("");
  const filter = search.trim().toLocaleLowerCase();
  return <section className="project-settings-directory" aria-label="项目设定">
    <label className="workspace-search"><Search size={16} aria-hidden /><input aria-label="搜索项目设定" placeholder="搜索项目设定…" value={search} onChange={event => setSearch(event.target.value)} /></label>
    <header><strong>项目设定</strong>{!readOnly && <button disabled={disabled} onClick={() => onOpen("new:character")}><Plus size={14} />新建</button>}</header>
    {query.isPending && <p role="status">正在读取设定…</p>}
    {query.isError && <p role="alert">{apiErrorMessage(query.error)}<button onClick={() => void query.refetch()}>重试</button></p>}
    {(Object.keys(settingLabels) as CardKind[]).map(kind => {
      const Icon = settingIcons[kind];
      const items = query.data?.filter(item => item.kind === kind) ?? [];
      const visible = items.filter(item => !filter || `${item.title} ${item.design ?? ""}`.toLocaleLowerCase().includes(filter));
      const open = !!filter || expanded.includes(kind);
      return <div key={kind}><button className="setting-category" aria-expanded={open} onClick={() => setExpanded(open ? expanded.filter(k => k !== kind) : [...expanded, kind])}>
        {open ? <ChevronDown size={14} /> : <ChevronRight size={14} />}<Icon size={16} />{settingLabels[kind]}<small>{items.length}</small></button>
        {open && <ul>{visible.map(item => <li key={item.id}><button disabled={disabled} aria-current={item.id === selected ? "page" : undefined} onClick={() => onOpen(item.id)}>
          <Icon size={15} aria-hidden /><span title={item.title}>{item.title}</span></button></li>)}
          {!readOnly && <li><button disabled={disabled} onClick={() => onOpen(`new:${kind}`)}><Plus size={14} />新建{settingLabels[kind]}</button></li>}
        </ul>}
      </div>;
    })}
    {query.isSuccess && filter && !query.data.some(item => `${item.title} ${item.design ?? ""}`.toLocaleLowerCase().includes(filter)) && <p role="status">没有匹配的项目设定</p>}
  </section>;
}
export type SettingEditorHandle = { beforeLeave: () => Promise<boolean> };
export function ProjectSettingEditor({ project, id, readOnly, onClose, onCreated, editorRef, onLocate }: {
  onLocate: (episode: string, group: string, shot: string) => void;
  project: string; id: string; readOnly: boolean; onClose: () => void; onCreated: (id: string) => void; editorRef: Ref<SettingEditorHandle>;
}) {
  const client = useQueryClient();
  const query = useProjectSettings(project);
  const library = useQuery({ queryKey: cardsKey, queryFn: ({ signal }) => listCards(signal) });
  const script = useQuery({ queryKey: scriptKey(project), queryFn: ({ signal }) => getScript(project, signal) });
  const usages = (script.data?.episodes ?? []).flatMap(episode => episode.scenes.flatMap(group => group.shots
    .filter(shot => shot.blocks.some(block => block.speaker_setting_id === id || block.mentions?.some(mention => mention.setting_id === id)))
    .map(shot => ({ episode, group, shot }))));
  const existing = query.data?.find(item => item.id === id);
  const [draft, setDraft] = useState<ProjectSetting | undefined>(() => id.startsWith("new:") ? {
    id: "", project_id: project, kind: id.split(":")[1] as CardKind, title: "", design: "", card_id: null, revision: 0,
  } : undefined);
  useEffect(() => { if (!draft && existing) setDraft(existing); }, [existing, draft]);
  const [busy, setBusy] = useState(false);
  const flight = useRef(false);
  const [notice, setNotice] = useState("");
  const [picking, setPicking] = useState(false);
  const [openCard, setOpenCard] = useState("");
  const confirmation = useConfirmation();
  const dirty = !!draft && (draft.title !== (existing?.title ?? "") || draft.design !== (existing?.design ?? ""));
  const busyRef = useRef(busy); busyRef.current = busy;
  useImperativeHandle(editorRef, () => ({ beforeLeave: async () => !busyRef.current && (!dirty || await confirmation.confirm({
    title: "离开设定编辑？", description: "尚未保存的名称、描述将被舍弃。", confirmLabel: "舍弃修改", cancelLabel: "继续编辑",
  })) }), [dirty, confirmation]);
  useEffect(() => {
    if (!dirty) return;
    const warn = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);
  async function run(action: () => Promise<void>) {
    if (flight.current) return; flight.current = true;
    setBusy(true); setNotice("");
    try { await action(); } catch (error) { setNotice(apiErrorMessage(error)); } finally { flight.current = false; setBusy(false); }
  }
  async function save() {
    if (!draft || !draft.title.trim()) return;
    let token: string | undefined;
    if (draft.id && draft.card_id && dirty) {
      const impact = await settingImpact(draft);
      if (!await confirmation.confirm({ title: "保存并同步关联设定？", confirmLabel: "保存并同步", description:
        <SettingConfirmation impact={impact} source={draft} target={impact.setting!} /> })) return;
      token = impact.confirmation;
    }
    const next = draft.id ? await updateSetting(draft, token) : await createSetting(project, draft);
    setDraft(next);
    await refreshSettings(client);
    if (!draft.id) onCreated(next.id);
    setNotice("设定已保存");
  }
  async function link(cardId: string) {
    if (!draft) return;
    const impact = await settingImpact(draft, cardId);
    if (!await confirmation.confirm({ title: "用设定卡覆盖当前设定？", confirmLabel: "覆盖并关联", description:
      <SettingConfirmation impact={impact} source={impact.card!} target={draft} /> })) return;
    const result = await associateSetting(draft, { action: "link", card_id: cardId, direction: "card_to_setting", confirmation: impact.confirmation });
    setDraft(result.setting); await refreshSettings(client); setNotice("已关联，名称和描述会持续双向同步");
  }
  if (!draft) return <section className="project-setting-editor"><button onClick={onClose}>返回剧本</button>
    {query.isError ? <p role="alert">{apiErrorMessage(query.error)}<button onClick={() => void query.refetch()}>重试</button></p> : <p>{query.isPending ? "正在读取设定…" : "该项目设定已不可用"}</p>}</section>;
  const label = settingLabels[draft.kind];
  const Icon = settingIcons[draft.kind];
  const linked = library.data?.find(item => item.id === draft.card_id);
  return <section className="project-setting-editor" aria-label={`${label}设定编辑`}>
    <header><span>项目设定 / {label} / {draft.title || `新建${label}`}</span><button onClick={onClose} disabled={busy}><ArrowLeft size={15} />返回剧本</button></header>
    <div className="setting-editor-heading"><div><h2>{draft.title || `新建${label}`}</h2><p>项目{label}</p>
      {draft.card_id && <small>名称与描述将同步至关联设定卡</small>}</div>
      {!readOnly && <button className="creative-primary" disabled={busy || !draft.title.trim() || !dirty} onClick={() => void run(save)}>保存设定</button>}</div>
    <div className="setting-editor-layout">
      <section className="setting-editor-main" aria-label="基本信息"><h3>基本信息</h3>
        <div className="setting-text-fields"><label>名称<input maxLength={120} value={draft.title} readOnly={readOnly} disabled={busy}
          onChange={event => { setNotice(""); setDraft({ ...draft, title: event.target.value }); }} /></label>
          <label>描述<textarea rows={10} maxLength={12000} value={draft.design ?? ""} readOnly={readOnly} disabled={busy}
            onChange={event => { setNotice(""); setDraft({ ...draft, design: event.target.value }); }} /></label></div>
      </section>
      <aside className="setting-editor-context" aria-label="关联与引用">
        <section className="setting-card-association" aria-label="关联设定卡">
          <header><h3><Link2 size={17} aria-hidden />关联设定卡</h3>
            {draft.card_id && !readOnly && <BoardMenu label="设定卡关联操作" items={[
              { label: "更换关联", disabled: busy || dirty, onSelect: () => setPicking(true) },
              { label: "解除关联", disabled: busy || dirty, danger: true, onSelect: () => void run(async () => {
                if (!await confirmation.confirm({ title: "解除关联？", description: "保留双方当前的名称、描述，停止后续同步。", confirmLabel: "解除关联" })) return;
                const result = await associateSetting(draft, { action: "unlink" }); setDraft(result.setting); await refreshSettings(client);
              }) },
            ]} />}
          </header>
          {draft.card_id ? <>
            <div className="setting-linked-card"><span className="setting-linked-icon"><Icon size={21} aria-hidden /></span>
              <strong>{linked?.title ?? (library.isPending ? "正在读取关联卡…" : "关联卡已不可用")}</strong></div>
            <div className="setting-linked-status"><span>{linked ? "已关联 · 双向同步" : "关联暂不可用"}</span>
              <button disabled={busy || dirty || !linked} onClick={() => setOpenCard(draft.card_id!)}>打开设定卡<ArrowUpRight size={13} aria-hidden /></button></div>
            <p>图片、语音与模型在设定卡中管理。</p>
          </> : <><p>尚未关联设定卡</p>{!readOnly && <div className="setting-association-actions">
            <button disabled={busy || dirty || !draft.id} onClick={() => void run(async () => {
              const result = await associateSetting(draft, { action: "create" }); setDraft(result.setting); await refreshSettings(client);
              setNotice("已根据当前名称、描述创建并关联设定卡");
            })}><Plus size={15} />创建并关联{label}卡</button>
            <button disabled={busy || dirty || !draft.id} onClick={() => setPicking(true)}><Link2 size={15} />关联已有{label}卡</button>
          </div>}</>}
          {(dirty || !draft.id) && !readOnly && <p>请先保存当前设定，再调整关联。</p>}
          {library.isError && <p role="alert">{apiErrorMessage(library.error)}<button onClick={() => void library.refetch()}>重试</button></p>}
        </section>
        <section className="setting-usages" aria-label="引用镜头"><header><h3>引用镜头</h3><span>{usages.length}</span></header>
          {usages.map(({ episode, group, shot }) => <button key={shot.id} disabled={busy} onClick={() => onLocate(episode.id, group.id, shot.id)}>
            <span><strong>{shot.title}</strong><small>{episode.title} · {group.title}</small></span><ChevronRight size={15} aria-hidden /></button>)}
          {script.isPending ? <p role="status">正在读取引用镜头…</p> : !usages.length && !script.isError && <p>还没有镜头引用此设定。</p>}
          {script.isError && <p role="alert">引用位置读取失败<button onClick={() => void script.refetch()}>重试</button></p>}
        </section>
      </aside>
    </div>
    {notice && <p role="status">{notice}{draft.id && <button disabled={busy} onClick={() => void run(async () => {
      if (!await confirmation.confirm({ title: "载入已保存版本？", description: "当前未保存的名称和描述会被舍弃。", confirmLabel: "载入已保存版本", cancelLabel: "保留草稿" })) return;
      const result = await query.refetch(); if (result.error) throw result.error;
      const saved = result.data?.find(item => item.id === draft.id); if (saved) setDraft(saved);
    })}>载入已保存版本</button>}</p>}
    {picking && <SearchablePickerDialog title={`关联已有${label}卡`} searchLabel={`搜索${label}卡`}
      loading={library.isPending} error={library.isError ? apiErrorMessage(library.error) : undefined}
      items={(library.data ?? []).filter(item => item.kind === draft.kind && !item.archived).map(item => ({ id: item.id, label: item.title, detail: item.design ?? "" }))}
      onClose={() => setPicking(false)} onChoose={async item => { if (item) { setPicking(false); await run(() => link(item.id)); } }} />}
    {openCard && <AssetCards project={project} initialCardId={openCard} readOnly={readOnly} onCloseCard={() => {
      setOpenCard(""); void refreshSettings(client).then(() => setDraft(undefined));
    }} />}
    {confirmation.dialog}
  </section>;
}
