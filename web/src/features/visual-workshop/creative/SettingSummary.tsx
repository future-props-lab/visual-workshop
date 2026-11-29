import type { ProjectSetting } from "./projectSettingsApi";
import { settingLabels } from "./projectSettingsApi";
import { settingIcons } from "./settingIcons";
import type { ScriptScene } from "./api";
export function textSettingIds(shot?: ScriptScene, range?: { start?: number | null; end?: number | null }) {
  let offset = 0;
  const ids = new Set<string>();
  for (const block of shot?.blocks ?? []) {
    if (block.speaker_setting_id && !(range?.start != null && range.end != null &&
      (offset + block.text.length <= range.start || offset >= range.end))) ids.add(block.speaker_setting_id);
    for (const mention of block.mentions ?? []) {
      if (range?.start != null && range.end != null && (offset + mention.end <= range.start || offset + mention.start >= range.end)) continue;
      ids.add(mention.setting_id);
    }
    offset += block.text.length + block.separator.length;
  }
  return [...ids];
}
/** Summaries and production links follow references in the current text only. */
export function shotSettingIds(shot?: ScriptScene, range?: { start?: number | null; end?: number | null }) {
  return textSettingIds(shot, range);
}
export function SettingSummary({ items, heading = "关联项目设定" }: { items: ProjectSetting[]; heading?: string }) {
  if (!items.length) return null;
  return <section className="shot-setting-summary" aria-label={heading}><h3>{heading}</h3>
    {items.map(item => { const Icon = settingIcons[item.kind]; return <div key={item.id} className="shot-setting-item">
      <Icon size={16} /><div><strong>{item.title}</strong><small>{settingLabels[item.kind]}{item.card_id ? " · 已关联设定卡" : ""}</small>
        {item.design && <p>{item.design}</p>}</div>
    </div>; })}
    <small>名称、描述来自当前项目设定。</small>
  </section>;
}
