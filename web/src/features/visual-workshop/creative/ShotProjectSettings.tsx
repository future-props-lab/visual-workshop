import type { ScriptScene } from "./api";
import type { ProjectSetting } from "./projectSettingsApi";
import { settingIcons } from "./settingIcons";
import { textSettingIds } from "./SettingSummary";

const headings = { scene: "关联场景", character: "出场角色", prop: "使用道具" };

export function ShotProjectSettings({ shot, settings, loading, failed, busy, onRetry, onLocate }: {
  shot: ScriptScene;
  settings: ProjectSetting[];
  loading: boolean;
  failed: boolean;
  busy: boolean;
  onRetry: () => void;
  onLocate: (id: string) => void;
}) {
  const ids = textSettingIds(shot);
  return <section className="shot-project-settings" aria-label="关联项目设定">
    <header><h3>关联项目设定</h3><small>根据正文引用自动展示</small></header>
    {loading && <p role="status" className="script-empty">正在读取设定…</p>}
    {failed && <p role="alert" className="script-empty">项目设定读取失败 <button type="button" onClick={onRetry}>重试</button></p>}
    {!loading && !failed && <>
      {(["scene", "character", "prop"] as const).map(kind => {
        const Icon = settingIcons[kind];
        const items = settings.filter(item => item.kind === kind && ids.includes(item.id));
        return <div className="shot-setting-group" key={kind} role="group" aria-label={headings[kind]}>
          <h4><Icon size={16} aria-hidden />{headings[kind]}</h4>
          <div className="shot-setting-chips">
            {items.map(item => <div className="shot-setting-chip" key={item.id} title={item.design || undefined}>
              <Icon size={15} aria-hidden /><span>{item.title}</span>
              <button type="button" className="shot-setting-origin" aria-label={`定位正文引用：${item.title}`}
                disabled={busy} onClick={() => onLocate(item.id)}>定位</button>
            </div>)}
            {!items.length && <span className="shot-setting-none">暂无引用</span>}
          </div>
        </div>;
      })}
      {ids.filter(id => !settings.some(item => item.id === id)).map(id => <p key={id} className="script-empty" role="alert">
        引用的设定已不可用 <button type="button" disabled={busy} onClick={() => onLocate(id)}>定位正文引用</button>
      </p>)}
    </>}
  </section>;
}
