import { useLayoutEffect, useRef, useState } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { settingIcons } from "./settingIcons";
import type { ProjectSetting } from "./projectSettingsApi";
import type { ScriptMention } from "./scriptMentions";
import { EntityPicker } from "./EntityPicker";
export type MentionValue = { text: string; mentions: ScriptMention[] };
/** Serialize only text and known atomic references; pasted markup is never trusted. */
export function readMentionDOM(root: Node): MentionValue {
  let text = ""; const mentions: ScriptMention[] = [];
  function visit(node: Node) {
    if (node.nodeType === Node.TEXT_NODE) { text += node.textContent ?? ""; return; }
    if (!(node instanceof Element) && node !== root) return;
    if (node instanceof HTMLElement && node.dataset.settingId) {
      const title = node.dataset.title ?? "";
      mentions.push({ setting_id: node.dataset.settingId, start: text.length, end: text.length + title.length });
      text += title; return;
    }
    if (node instanceof Element && node.tagName === "BR") { text += "\n"; return; }
    if (node !== root && node instanceof Element && /^(DIV|P)$/.test(node.tagName) && text && !text.endsWith("\n")) text += "\n";
    node.childNodes.forEach(visit);
  }
  root.childNodes.forEach(visit);
  return { text, mentions };
}
function at(root: HTMLElement, end: boolean) {
  const selection = window.getSelection();
  if (!selection?.rangeCount || !root.contains(selection.anchorNode)) return 0;
  const current = selection.getRangeAt(0);
  const range = document.createRange(); range.selectNodeContents(root);
  range.setEnd(end ? current.endContainer : current.startContainer, end ? current.endOffset : current.startOffset);
  return readMentionDOM(range.cloneContents()).text.length;
}
export function selectMentionRange(root: HTMLElement, start: number, end = start) {
  function endpoint(offset: number): { node: Node; offset: number } {
    let remaining = offset;
    let found: { node: Node; offset: number } | undefined;
    function visit(node: Node) {
      if (found) return;
      if (node instanceof HTMLElement && node.dataset.settingId) {
        const length = (node.dataset.title ?? "").length;
        if (remaining <= length) {
          const siblings = Array.from(node.parentNode!.childNodes);
          found = { node: node.parentNode!, offset: siblings.indexOf(node) + (remaining > 0 ? 1 : 0) };
        } else remaining -= length;
      } else if (node.nodeType === Node.TEXT_NODE) {
        const length = node.textContent?.length ?? 0;
        if (remaining <= length) found = { node, offset: remaining }; else remaining -= length;
      } else node.childNodes.forEach(visit);
    }
    root.childNodes.forEach(visit);
    return found ?? { node: root, offset: root.childNodes.length };
  }
  const range = document.createRange(); const a = endpoint(start), b = endpoint(end);
  range.setStart(a.node, a.offset); range.setEnd(b.node, b.offset);
  root.focus();
  const selection = window.getSelection(); selection?.removeAllRanges(); selection?.addRange(range);
}
export function ScriptMentionEditor({ value, settings, disabled, readOnly, label, blockId, onChange, onSelection }: {
  value: MentionValue; settings: ProjectSetting[]; disabled: boolean; readOnly: boolean; label: string; blockId: string;
  onChange: (value: MentionValue) => void; onSelection: (start: number, end: number) => void;
}) {
  const root = useRef<HTMLDivElement>(null);
  const composing = useRef(false);
  const valueRef = useRef(value); valueRef.current = value;
  const history = useRef<{ undo: MentionValue[]; redo: MentionValue[] }>({ undo: [], redo: [] });
  const caret = useRef<number | undefined>(undefined);
  const [picker, setPicker] = useState<{ start: number; end: number; anchor: DOMRect; current?: string; search?: string }>();
  const [renderVersion, setRenderVersion] = useState(0);
  useLayoutEffect(() => {
    const el = root.current;
    if (!el || composing.current) return;
    const current = readMentionDOM(el);
    if (!renderVersion && JSON.stringify(current) === JSON.stringify(value)) return;
    const focused = document.activeElement === el;
    const offset = caret.current ?? (focused ? at(el, true) : undefined);
    const nodes: Node[] = []; let cursor = 0;
    for (const mention of value.mentions) {
      nodes.push(document.createTextNode(value.text.slice(cursor, mention.start)));
      const setting = settings.find(item => item.id === mention.setting_id);
      const span = document.createElement("span");
      span.className = "script-entity-token"; span.contentEditable = "false";
      span.dataset.settingId = mention.setting_id; span.dataset.title = value.text.slice(mention.start, mention.end);
      span.dataset.start = String(mention.start); span.dataset.end = String(mention.end);
      span.tabIndex = readOnly || disabled ? -1 : 0; span.setAttribute("role", "button");
      span.setAttribute("aria-label", `切换设定：${span.dataset.title}`);
      const Icon = settingIcons[setting?.kind ?? "character"];
      const parsed = new DOMParser().parseFromString(renderToStaticMarkup(<Icon size={15} aria-hidden />), "image/svg+xml");
      span.append(document.importNode(parsed.documentElement, true), document.createTextNode(span.dataset.title));
      nodes.push(span); cursor = mention.end;
    }
    nodes.push(document.createTextNode(value.text.slice(cursor)));
    el.replaceChildren(...nodes);
    if (offset !== undefined && !picker) { el.focus(); selectMentionRange(el, offset); }
    caret.current = undefined;
  }, [value.text, JSON.stringify(value.mentions), settings, renderVersion, disabled, readOnly]);
  function change(next: MentionValue, position?: number, record = true) {
    if (record) { history.current.undo.push(valueRef.current); history.current.redo = []; }
    caret.current = position; onChange(next); setRenderVersion(v => v + 1);
  }
  function input() {
    if (composing.current || !root.current) return;
    const next = readMentionDOM(root.current); const position = at(root.current, true);
    change(next, position);
    const match = /@([^@\s]*)$/.exec(next.text.slice(0, position));
    if (match) {
      const range = window.getSelection()?.getRangeAt(0); const rect = range?.getBoundingClientRect();
      setPicker({ start: position - match[1].length - 1, end: position, search: match[1], anchor: rect?.width || rect?.height ? rect : root.current.getBoundingClientRect() });
    }
  }
  function openToken(target: EventTarget | null) {
    const token = target instanceof Element ? target.closest<HTMLElement>("[data-setting-id]") : null;
    if (!token || disabled || readOnly) return;
    setPicker({ start: Number(token.dataset.start), end: Number(token.dataset.end), current: token.dataset.settingId, anchor: token.getBoundingClientRect() });
  }
  return <div className="script-mention-field">
    <div ref={root} className="script-mention-editable" role="textbox" aria-label={label} aria-multiline="true" data-block-id={blockId}
      contentEditable={!disabled && !readOnly} suppressContentEditableWarning tabIndex={disabled ? -1 : 0} aria-readonly={readOnly || undefined}
      onInput={input} onCompositionStart={() => { composing.current = true; }} onCompositionEnd={() => { composing.current = false; input(); }}
      onClick={event => openToken(event.target)}
      onMouseUp={event => { if (event.target instanceof Element && event.target.closest("[data-setting-id]")) return; if (!root.current) return; const start = at(root.current, false), end = at(root.current, true); if (end > start) onSelection(start, end); }}
      onPaste={event => { event.preventDefault(); if (!disabled && !readOnly) document.execCommand("insertText", false, event.clipboardData.getData("text/plain")); }}
      onKeyDown={event => {
        if (event.nativeEvent.isComposing || disabled || readOnly) return;
        if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "z") {
          event.preventDefault(); const from = event.shiftKey ? history.current.redo : history.current.undo;
          const to = event.shiftKey ? history.current.undo : history.current.redo;
          const next = from.pop(); if (next) { to.push(value); change(next, next.text.length, false); } return;
        }
        if (event.key === "Enter" && event.target !== root.current) { event.preventDefault(); openToken(event.target); }
        else if (event.key === "Enter") { event.preventDefault(); document.execCommand("insertText", false, "\n"); }
      }} />
    {picker && <EntityPicker items={settings} anchor={picker.anchor} current={picker.current} initialSearch={picker.search}
      replacing={!!picker.current} onClose={() => { setPicker(undefined); root.current?.focus(); }} onChoose={setting => {
        const delta = setting.title.length - (picker.end - picker.start);
        const next = { text: value.text.slice(0, picker.start) + setting.title + value.text.slice(picker.end), mentions: [
          ...value.mentions.filter(item => item.end <= picker.start),
          { setting_id: setting.id, start: picker.start, end: picker.start + setting.title.length },
          ...value.mentions.filter(item => item.start >= picker.end).map(item => ({ ...item, start: item.start + delta, end: item.end + delta })),
        ] };
        setPicker(undefined); change(next, picker.start + setting.title.length); root.current?.focus();
      }} />}
  </div>;
}
