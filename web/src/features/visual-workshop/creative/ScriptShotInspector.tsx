import { ShotProjectSettings } from "./ShotProjectSettings";
import type { ProjectSetting } from "./projectSettingsApi";
import { ArrowUpRight } from "lucide-react";
import type { VisualCanvasNode } from "../api";
import type { Shot } from "../storyboard/api";
import { nodeParameters } from "../storyboard/nodeParameters";
import type { ScriptScene } from "./api";
export function ScriptShotInspector({
  shot,
  nodes,
  productions,
  busy,
  onOpenNode,
  settings,
  settingsLoading,
  settingsFailed,
  onRetrySettings,
  onLocateSetting,
}: {
  shot: ScriptScene;
  settings: ProjectSetting[];
  settingsLoading: boolean;
  settingsFailed: boolean;
  onRetrySettings: () => void;
  onLocateSetting: (id: string) => void;
  nodes: VisualCanvasNode[];
  productions: Shot[];
  busy: boolean;
  onOpenNode?: (id: string) => void;
}) {
  return (
    <aside className="script-shot-inspector" aria-label="镜头属性">
      <h2>镜头属性</h2>
      <ShotProjectSettings shot={shot} settings={settings} loading={settingsLoading} failed={settingsFailed}
        busy={busy} onRetry={onRetrySettings} onLocate={onLocateSetting} />
      <section className="script-generation-summary">
        <h3>生成节点参数</h3>
        {!productions.length && <p className="script-empty">未绑定生成节点</p>}
        {productions.map((shot) => {
          const { node, draft, label } = nodeParameters(shot, nodes);
          return (
            <div className="script-node-summary" key={shot.id}>
              <strong>{node?.title ?? shot.title}</strong>
              <p>
                {label}
                {draft ? ` · ${draft.resolution || "清晰度未设置"}` : ""}
              </p>
              {(shot.shot_size || shot.camera_motion) && (
                <small>
                  {[shot.shot_size, shot.camera_motion]
                    .filter(Boolean)
                    .join(" · ")}
                  （制作分镜）
                </small>
              )}
              {node && onOpenNode && (
                <button
                  className="script-inline-link"
                  disabled={busy}
                  onClick={() => onOpenNode(node.id)}
                >
                  打开生成节点
                  <ArrowUpRight size={13} />
                </button>
              )}
            </div>
          );
        })}
      </section>
    </aside>
  );
}
