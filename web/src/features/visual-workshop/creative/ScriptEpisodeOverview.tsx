import { ArrowDown, ArrowUp, ChevronRight } from "lucide-react";
import type { ScriptScene } from "./api";
import type { ProjectSetting } from "./projectSettingsApi";
import { settingLabels } from "./projectSettingsApi";
import { settingIcons } from "./settingIcons";
import { textSettingIds } from "./SettingSummary";
import { BoardMenu } from "../board/BoardMenu";
import "./script-episode.css";

type Episode = { id: string; title: string; scenes: ScriptScene[] };

export function ScriptEpisodeOverview({ episode, showHeading = true, settings, busy, readOnly, onOrder, onEdit }: {
  episode: Episode;
  showHeading?: boolean;
  settings: ProjectSetting[];
  busy: boolean;
  readOnly: boolean;
  onOrder: (scenes: Episode["scenes"]) => void;
  onEdit: (id: string) => void;
}) {
  function reorder(index: number, delta: number) {
    if (busy || readOnly) return;
    const to = index + delta;
    if (to < 0 || to >= episode.scenes.length) return;
    const scenes = [...episode.scenes];
    [scenes[index], scenes[to]] = [scenes[to], scenes[index]];
    onOrder(scenes);
  }
  return (
    <section className="script-episode-overview" aria-label="场景镜头">
      {showHeading && <h2 className="script-episode-heading">{episode.title}</h2>}
      <ol className="script-episode-sequence" aria-label="场景镜头顺序">
        {episode.scenes.map((shot, index) => {
          const ids = new Set(textSettingIds(shot));
          const references = (["character", "scene", "prop"] as const).map(kind => ({
            kind, items: settings.filter(item => item.kind === kind && ids.has(item.id)),
          })).filter(group => group.items.length);
          const excerpt = (shot.blocks.find(block => block.kind === "narrative" && block.text.trim())?.text
            || shot.blocks.find(block => block.text.trim())?.text || shot.text).replace(/\s+/g, " ").trim();
          const summary = excerpt.match(/^.*?[。！？!?]/u)?.[0] ?? excerpt;
          return (
            <li key={shot.id} className="script-episode-row">
              <button type="button" className="script-shot-row-link" disabled={busy}
                aria-label={`编辑镜头 ${shot.title}`} onClick={() => onEdit(shot.id)}>
                <span className="script-episode-number">{String(index + 1).padStart(2, "0")}</span>
                <strong className="script-shot-row-title">{shot.title}</strong>
                <span className="script-shot-row-summary">{summary}</span>
                <ChevronRight className="script-shot-row-arrow" size={16} aria-hidden />
                {references.length > 0 && <span className="script-shot-row-references">
                  {references.map(({ kind, items }) => {
                    const Icon = settingIcons[kind];
                    return <span key={kind} className="script-shot-row-settings" role="group" aria-label={settingLabels[kind]}>
                      {items.map(item => <span key={item.id} className="script-shot-setting-tag">
                        <Icon size={14} aria-hidden /><span>{item.title}</span>
                      </span>)}
                    </span>;
                  })}
                </span>}
              </button>
              {!readOnly && episode.scenes.length > 1 && <BoardMenu
                label={`调整镜头顺序 ${shot.title}`} triggerClassName="script-shot-row-menu"
                items={[-1, 1].map(delta => ({
                  label: delta < 0 ? "上移镜头" : "下移镜头",
                  icon: delta < 0 ? <ArrowUp size={14} /> : <ArrowDown size={14} />,
                  disabled: busy || index + delta < 0 || index + delta >= episode.scenes.length,
                  onSelect: () => reorder(index, delta),
                }))} />}
            </li>
          );
        })}
      </ol>
    </section>
  );
}
