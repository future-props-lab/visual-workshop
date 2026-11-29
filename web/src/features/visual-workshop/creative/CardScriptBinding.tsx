import { useState } from "react";
import { Link2, Plus, X } from "lucide-react";
import { apiErrorMessage } from "@platform/api/errors";
import { SearchablePickerDialog } from "@shared/ui/SearchablePickerDialog";
import type { Card } from "./api";
import { scriptBindingLabels } from "./scriptCardBindings";
import type { useScriptCardBinding } from "./useScriptCardBinding";

export function CardScriptBinding({ project, card, binding, busy, readOnly, onSelected }: {
  project?: string;
  card: Card;
  binding: ReturnType<typeof useScriptCardBinding>;
  busy: boolean;
  readOnly: boolean;
  onSelected: (name: string) => void;
}) {
  const [picking, setPicking] = useState(false);
  const label = scriptBindingLabels[card.kind];
  const selected = binding.targets.filter(target => target.cardIds.includes(card.id));
  return (
    <section className="card-script-binding" aria-label={`绑定剧本${label}`}>
      <h4><Link2 size={16} aria-hidden /> 绑定剧本{label}</h4>
      {!project ? <p>在项目工作台中打开此卡，即可选择该剧本中的{label}。</p> : <>
        <p>{card.kind === "scene" ? "选择这张设定卡对应的剧本场景。" : `选择这张设定卡对应的剧本${label}，将关联该名称出现的所有场景。`}绑定随设定卡一起保存。</p>
        {binding.query.isPending && <p role="status">正在读取剧本…</p>}
        {binding.query.isError && <p role="alert">
          {apiErrorMessage(binding.query.error, "剧本读取失败")}
          <button type="button" disabled={busy} onClick={() => void binding.query.refetch()}>重试</button>
        </p>}
        <ul>
          {selected.map(target => <li key={target.id}>
            <span><strong>{target.label}</strong><small>{target.detail}</small></span>
            {!readOnly && <button type="button" className="creative-quiet" aria-label={`解除剧本${label}绑定：${target.label}`}
              disabled={busy} onClick={() => binding.change([target], false)}><X size={14} aria-hidden /></button>}
          </li>)}
        </ul>
        {!binding.query.isPending && !selected.length && <small>尚未绑定剧本{label}</small>}
        {!readOnly && <button type="button" className="searchable-picker-trigger" aria-haspopup="dialog"
          disabled={busy || card.archived || !binding.query.data || (!binding.dirty && binding.query.isFetching)}
          onClick={() => setPicking(true)}><span>选择剧本{label}</span><Plus size={15} aria-hidden /></button>}
        {binding.query.isSuccess && !binding.targets.length && <small>
          {card.kind === "scene" ? "剧本中还没有场景，请先添加场景。" : card.kind === "character"
            ? "剧本中还没有人物，请先填写对白角色名或场景的人物说明。"
            : "剧本中还没有道具，请先填写场景的道具说明，多个名称用顿号分隔。"}
        </small>}
      </>}
      {picking && <SearchablePickerDialog
        title={`选择剧本${label}`} searchLabel={`搜索剧本${label}`} onClose={() => setPicking(false)} onChoose={() => {}}
        items={binding.targets.map(target => ({ ...target,
          detail: `${target.detail}${target.cardIds.length ? target.cardIds.every(id => id === card.id) ? " · 已绑定此卡" : " · 已绑定其他设定卡" : ""}`,
          disabled: target.cardIds.length > 0,
        }))}
        multi={{ confirmLabel: "确定绑定", onChoose: items => {
          const chosen = binding.targets.filter(target => items.some(item => item.id === target.id));
          binding.change(chosen, true);
          if (chosen[0]) onSelected(chosen[0].label);
        } }}
      />}
    </section>
  );
}
