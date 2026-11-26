import { CustomSelect } from "@shared/ui/CustomSelect";
import type { ScriptGroup } from "./api";

const extraFields = [
  ["synopsis", "剧情概述", 12000],
  ["characters", "人物说明", 1200],
  ["props", "道具说明", 1200],
  ["atmosphere", "氛围", 1200],
  ["cinematography", "摄影说明", 1200],
] as const;

/** Editing is explicitly opened from the scene overview; empty metadata is not
 * presented as a checklist on the normal reading screen. */
export function ScriptSceneOverview({
  scene,
  busy,
  readOnly,
  onChange,
}: {
  scene: ScriptGroup;
  busy: boolean;
  readOnly: boolean;
  onChange: (patch: Partial<ScriptGroup>) => void;
}) {
  return (
    <div className="script-scene-form" aria-label="场景基本设定">
      <div className="script-scene-details">
        <label>
          内外景
          <CustomSelect
            ariaLabel="内外景"
            value={scene.interior ?? ""}
            disabled={busy || readOnly}
            options={["", "内景", "外景", "内外景"].map((value) => ({
              value,
              label: value || "不指定",
            }))}
            onChange={(value) =>
              onChange({ interior: value as ScriptGroup["interior"] })
            }
          />
        </label>
        <label>
          地点
          <input
            aria-label="地点"
            value={scene.location ?? ""}
            placeholder="如：实验室"
            disabled={busy || readOnly}
            maxLength={240}
            onChange={(e) => onChange({ location: e.target.value })}
          />
        </label>
        <label>
          时间
          <input
            aria-label="时间"
            value={scene.time ?? ""}
            placeholder="如：黄昏"
            disabled={busy || readOnly}
            maxLength={240}
            onChange={(e) => onChange({ time: e.target.value })}
          />
        </label>
      </div>
      <details className="script-extra-settings">
        <summary>补充场景说明</summary>
        <div className="script-scene-details">
          {extraFields.map(([key, label, limit]) => (
            <label
              key={key}
              className={key === "synopsis" ? "script-scene-synopsis" : ""}
            >
              {label}
              {key === "synopsis" ? (
                <textarea
                  rows={3}
                  aria-label={label}
                  value={scene[key] ?? ""}
                  maxLength={limit}
                  disabled={busy || readOnly}
                  onChange={(e) => onChange({ [key]: e.target.value })}
                />
              ) : (
                <input
                  aria-label={label}
                  value={scene[key] ?? ""}
                  maxLength={limit}
                  disabled={busy || readOnly}
                  onChange={(e) => onChange({ [key]: e.target.value })}
                />
              )}
            </label>
          ))}
        </div>
      </details>
    </div>
  );
}
