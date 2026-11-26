import { useState } from "react";
import * as Dialog from "@radix-ui/react-dialog";
import { ArrowLeftRight, X } from "lucide-react";
import { CustomSelect } from "@shared/ui/CustomSelect";
import type { usePromptVersions } from "./usePromptVersions";

export function InputComparisonDialog({ versions, onClose }: {
  versions: ReturnType<typeof usePromptVersions>;
  onClose: () => void;
}) {
  const [before, setBefore] = useState(versions.baseline?.id ?? "");
  const [after, setAfter] = useState(versions.comparison?.id ?? "");
  const options = versions.prompt_versions.map(version => ({
    value: version.id, label: version.name,
    description: version.id === versions.active_prompt_version_id ? "当前编辑版本" : undefined,
  }));
  const valid = before !== after && options.some(item => item.value === before) && options.some(item => item.value === after);
  return <Dialog.Root open onOpenChange={open => { if (!open) onClose(); }}>
    <Dialog.Portal>
      <Dialog.Overlay className="input-comparison-overlay" />
      <Dialog.Content className="input-comparison-dialog" onKeyDown={event => event.stopPropagation()}>
        <header><Dialog.Title>选择对比版本</Dialog.Title><Dialog.Close className="icon-btn" aria-label="关闭版本选择"><X size={18} /></Dialog.Close></header>
        <Dialog.Description>比较提示词和引用素材，当前编辑版本保持不变。</Dialog.Description>
        <div className="input-comparison-pair">
          <label>左侧版本<CustomSelect ariaLabel="左侧版本" value={before} options={options} onChange={setBefore} escapeClipping={false} /></label>
          <button className="icon-btn" type="button" aria-label="交换左右版本" onClick={() => { setBefore(after); setAfter(before); }}><ArrowLeftRight size={17} /></button>
          <label>右侧版本<CustomSelect ariaLabel="右侧版本" value={after} options={options} onChange={setAfter} escapeClipping={false} /></label>
        </div>
        {before === after && <p role="status">请选择两个不同版本。</p>}
        <footer><button type="button" className="btn" onClick={onClose}>取消</button><button type="button" className="btn primary" disabled={!valid || versions.busy}
          onClick={() => { versions.startComparison(before, after); onClose(); }}>查看 Diff</button></footer>
      </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>;
}
