import { useState } from "react";
import { Copy, Pencil, Plus, Trash2, Columns2 } from "lucide-react";
import { CustomSelect } from "@shared/ui/CustomSelect";
import { ConfirmDialog } from "@shared/ui/ConfirmDialog";
import { TextInputDialog } from "@shared/ui/TextInputDialog";
import type { PromptVersion, usePromptVersions } from "./usePromptVersions";
import "./prompt-versions.css";

export function PromptVersionControls({
  versions,
  inline = false,
}: {
  versions: ReturnType<typeof usePromptVersions>;
  inline?: boolean;
}) {
  const [dialog, setDialog] = useState<{
    action: "rename" | "delete";
    version: PromptVersion;
  }>();
  const active = versions.prompt_versions.find(
    (version) => version.id === versions.active_prompt_version_id,
  )!;
  const atLimit = versions.prompt_versions.length >= 20;
  return (
    <div
      className={`prompt-version-controls${inline ? " is-inline" : ""}`}
      role="group"
      aria-label="输入版本管理"
      onSubmit={(event) => event.stopPropagation()}
      aria-busy={versions.busy}
    >
      <div className="prompt-version-selection">
        <span>输入版本</span>
        <CustomSelect
          ariaLabel="输入版本"
          menuMinWidth={240}
          disabled={versions.busy}
          value={versions.active_prompt_version_id}
          options={versions.prompt_versions.map((version) => ({
            value: version.id,
            label: version.name,
          }))}
          onChange={versions.select}
        />
      </div>
      {versions.comparing && <CustomSelect className="input-baseline-select" ariaLabel="替换前基准输入版本"
        value={versions.baselineId} options={versions.prompt_versions.filter(item => item.id !== versions.active_prompt_version_id).map(item => ({ value: item.id, label: `对照 ${item.name}` }))}
        onChange={versions.setBaselineId} />}
      <div className="prompt-version-actions">
        <button type="button" aria-label={versions.comparing ? "退出输入对比" : "对比输入版本"}
          aria-pressed={versions.comparing} className={versions.comparing ? "is-active" : ""}
          disabled={versions.prompt_versions.length < 2 || versions.busy}
          title={versions.comparing ? "退出只读对比" : "比较提示词和引用素材"}
          onClick={() => versions.setComparing(!versions.comparing)}><Columns2 size={14} /></button>
        <button
          type="button"
          aria-label="新增输入版本"
          disabled={atLimit || versions.busy}
          title={atLimit ? "最多保留 20 个版本" : "新增空白版本"}
          onClick={() => versions.add()}
        >
          <Plus size={14} aria-hidden />
        </button>
        <button
          type="button"
          aria-label="复制输入版本"
          disabled={atLimit || versions.busy}
          title={atLimit ? "最多保留 20 个版本" : "复制当前版本"}
          onClick={() => versions.add(true)}
        >
          <Copy size={14} aria-hidden />
        </button>
        <button
          type="button"
          aria-label="重命名输入版本"
          title="重命名当前版本"
          onClick={() => setDialog({ action: "rename", version: active })}
        >
          <Pencil size={14} aria-hidden />
        </button>
        <button
          type="button"
          aria-label="删除输入版本"
          disabled={versions.prompt_versions.length <= 1 || versions.busy}
          title={
            versions.prompt_versions.length <= 1
              ? "至少保留一个版本"
              : "删除当前版本"
          }
          onClick={() => setDialog({ action: "delete", version: active })}
        >
          <Trash2 size={14} aria-hidden />
        </button>
      </div>
      {versions.message && <span className="input-version-message" role="status">{versions.message}</span>}
      <TextInputDialog
        open={dialog?.action === "rename"}
        title="重命名输入版本"
        label="版本名称"
        initialValue={dialog?.version.name}
        maxLength={120}
        onCancel={() => setDialog(undefined)}
        onConfirm={(name) => {
          if (dialog) versions.rename(dialog.version.id, name);
          setDialog(undefined);
        }}
      />
      <ConfirmDialog
        open={dialog?.action === "delete"}
        title="删除输入版本"
        description={`确定删除「${dialog?.version.name ?? ""}」及其提示词和引用配置？`}
        confirmLabel="删除版本"
        onCancel={() => setDialog(undefined)}
        onConfirm={() => {
          if (dialog) versions.remove(dialog.version.id);
          setDialog(undefined);
        }}
      />
    </div>
  );
}
