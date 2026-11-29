import { useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Check, Search, X } from "lucide-react";
import { settingLabels, type ProjectSetting } from "./projectSettingsApi";
import type { CardKind } from "./api";
import { settingIcons } from "./settingIcons";
export function EntityPicker({ items, anchor, current, initialSearch = "", replacing, onChoose, onClose, charactersOnly = false, kindOnly, disabledIds = [], actionLabel }: {
  charactersOnly?: boolean;
  kindOnly?: CardKind;
  disabledIds?: readonly string[];
  actionLabel?: string;
  items: ProjectSetting[]; anchor: DOMRect; current?: string; initialSearch?: string; replacing: boolean;
  onChoose: (item: ProjectSetting) => void; onClose: () => void;
}) {
  const [query, setQuery] = useState(initialSearch);
  const [kind, setKind] = useState<CardKind | "all">("all");
  const [active, setActive] = useState(0);
  const root = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const id = useId();
  const restrictedKind = charactersOnly ? "character" : kindOnly;
  const matches = items.filter(item => (!restrictedKind || item.kind === restrictedKind) && (kind === "all" || kind === item.kind) && `${item.title}\n${item.design}`.toLocaleLowerCase().includes(query.trim().toLocaleLowerCase()));
  const selectable = matches.flatMap((item, index) => disabledIds.includes(item.id) ? [] : [index]);
  const index = selectable.includes(active) ? active : (selectable[0] ?? -1);
  const [position, setPosition] = useState({ left: anchor.left, top: anchor.bottom + 6 });
  useLayoutEffect(() => {
    const height = root.current?.offsetHeight ?? 350;
    const width = root.current?.offsetWidth ?? 380;
    setPosition({ left: Math.max(8, Math.min(anchor.left, window.innerWidth - width - 8)),
      top: anchor.bottom + height + 8 < window.innerHeight ? anchor.bottom + 6 : Math.max(8, anchor.top - height - 6) });
  }, [anchor, matches.length]);
  useEffect(() => {
    input.current?.focus();
    const dismiss = (event: PointerEvent) => { if (!root.current?.contains(event.target as Node)) onClose(); };
    const scroll = (event: Event) => { if (!root.current?.contains(event.target as Node)) onClose(); };
    document.addEventListener("pointerdown", dismiss);
    window.addEventListener("resize", onClose);
    window.addEventListener("scroll", scroll, true);
    return () => { document.removeEventListener("pointerdown", dismiss); window.removeEventListener("resize", onClose); window.removeEventListener("scroll", scroll, true); };
  }, [onClose]);
  return createPortal(<div ref={root} className="script-entity-picker" role="dialog" aria-label={charactersOnly ? "选择说话角色" : "选择关联设定"} style={position}
    onKeyDown={event => {
      if (event.nativeEvent.isComposing) return;
      if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); onClose(); }
      if (event.key === "ArrowDown" || event.key === "ArrowUp") {
        event.preventDefault();
        if (selectable.length) setActive(selectable[(selectable.indexOf(index) + (event.key === "ArrowDown" ? 1 : -1) + selectable.length) % selectable.length]);
      }
      if (event.key === "Enter") { event.preventDefault(); if (matches[index] && !disabledIds.includes(matches[index].id)) onChoose(matches[index]); }
    }}>
    <header><strong>{charactersOnly ? "选择说话角色" : "选择关联设定"}</strong><button aria-label="关闭设定选择" onClick={onClose}><X size={15} /></button></header>
    <label className="entity-search"><Search size={16} /><input ref={input} value={query} placeholder={charactersOnly ? "搜索项目角色" : "搜索角色、道具或场景"} aria-label={charactersOnly ? "搜索项目角色" : "搜索角色、道具或场景"}
      role="combobox" aria-expanded="true" aria-controls={id} aria-activedescendant={matches[index] ? `${id}-${index}` : undefined}
      onChange={event => { setQuery(event.target.value); setActive(0); }} /></label>
    {!restrictedKind && <div className="entity-tabs" role="tablist" aria-label="设定类型">{(["all", "character", "scene", "prop"] as const).map(value => {
      const Icon = value === "all" ? undefined : settingIcons[value];
      return <button role="tab" key={value} aria-selected={kind === value} onClick={() => { setKind(value); setActive(0); }}>{Icon && <Icon size={14} aria-hidden />}{value === "all" ? "全部" : settingLabels[value]}</button>;
    })}</div>}
    <div className="entity-results" id={id} role="listbox" aria-label="可选设定">
      {matches.map((item, i) => { const Icon = settingIcons[item.kind]; return <button key={item.id} id={`${id}-${i}`} role="option"
        aria-selected={current === item.id || disabledIds.includes(item.id)} disabled={disabledIds.includes(item.id)} aria-disabled={disabledIds.includes(item.id) || undefined}
        className={i === index ? "is-highlighted" : ""} onMouseEnter={() => { if (!disabledIds.includes(item.id)) setActive(i); }} onClick={() => { if (!disabledIds.includes(item.id)) onChoose(item); }}>
        <Icon size={21} /><span><strong>{item.title}</strong><small>{item.design || "暂无描述"}</small></span>
        {disabledIds.includes(item.id) ? <><small>已添加</small><Check size={16} /></> : current === item.id && <><small>当前</small><Check size={16} /></>}<small>{settingLabels[item.kind]}</small>
      </button>; })}
      {!matches.length && <p>{items.length ? "没有匹配的设定" : "还没有项目设定，请先在左下角「项目设定」中新建。"}</p>}
    </div><footer>↑↓ 选择　Enter {actionLabel ?? (replacing ? "替换" : "插入")}　Esc 关闭</footer>
  </div>, document.body);
}
