import { Archive, ArchiveRestore, Trash2 } from "lucide-react";
import type { Card } from "./api";
export type CardManagementControls = {
  managing: boolean; selected: Set<string>; busy: boolean;
  onSelect: (card: Card, selected: boolean) => void;
  onArchive: (cards: Card[], archived: boolean) => void;
  onDelete: (cards: Card[]) => void;
};
export function CardManagementActions({ card, controls }: { card: Card; controls?: CardManagementControls }) {
  if (!controls) return null;
  return <div className="card-management-tools">
    {controls.managing && <label><input type="checkbox" aria-label={`选择${card.title}`} checked={controls.selected.has(card.id)} disabled={controls.busy} onChange={event => controls.onSelect(card, event.target.checked)} />选择</label>}
    <button type="button" className="creative-quiet" aria-label={`${card.archived ? "恢复" : "归档"}${card.title}`} title={card.archived ? "恢复卡片" : "归档"} disabled={controls.busy} onClick={() => controls.onArchive([card], !card.archived)}>{card.archived ? <ArchiveRestore size={14} /> : <Archive size={14} />}</button>
    {card.archived && <button type="button" className="creative-quiet" aria-label={`彻底删除${card.title}`} title="彻底删除" disabled={controls.busy} onClick={() => controls.onDelete([card])}><Trash2 size={14} /></button>}
  </div>;
}
