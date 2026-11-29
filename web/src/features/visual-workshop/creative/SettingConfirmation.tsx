import type { SettingImpact } from "./projectSettingsApi";
export function SettingConfirmation({ impact, source, target }: {
  impact: SettingImpact;
  source: { title: string; design?: string };
  target: { title: string; design?: string };
}) {
  const projects = new Set(impact.affected.map(item => item.project_id));
  return <div className="setting-confirmation">
    <p>将用所选对象的名称、描述覆盖当前对象。关联后，任一侧保存的修改都会同步到全部关联对象。</p>
    <table><thead><tr><th>字段</th><th>当前内容</th><th>替换后</th></tr></thead><tbody>
      <tr><th>名称</th><td>{target.title}</td><td>{source.title}</td></tr>
      <tr><th>描述</th><td>{target.design || "（空）"}</td><td>{source.design || "（空）"}</td></tr>
    </tbody></table>
    <p>影响 {projects.size} 个项目、{impact.affected.length} 项设定。</p>
    <ul>{impact.affected.map(item => <li key={item.id}>{item.project_title} / {item.title}</li>)}</ul>
    <p>只同步名称和描述，卡片的图片、语音和模型保持原状。</p>
  </div>;
}
