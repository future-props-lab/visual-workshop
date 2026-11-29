import { LoadingScene } from "@shared/ui/LoadingScene";
import { useRef, type ChangeEvent } from "react";
import { Copy, Download, Upload } from "lucide-react";

export function ProjectSnapshotImportButton({
  pending,
  onImport,
}: {
  pending: boolean;
  onImport: (file: File) => void;
}) {
  const input = useRef<HTMLInputElement>(null);
  const selected = (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (file) onImport(file);
  };
  return (
    <>
      <button
        type="button"
        className="workshop-secondary"
        disabled={pending}
        onClick={() => input.current?.click()}
      >
        {pending ? <LoadingScene /> : <Upload aria-hidden />}
        {pending ? "正在导入…" : "导入快照"}
      </button>
      <input
        ref={input}
        className="project-snapshot-file-input"
        type="file"
        accept=".zip,application/zip"
        aria-label="选择项目快照压缩包"
        onChange={selected}
      />
    </>
  );
}

export function ProjectSnapshotCardActions({
  title,
  exporting,
  copying,
  copyDisabled,
  onExport,
  onCopy,
}: {
  title: string;
  exporting: boolean;
  copying: boolean;
  copyDisabled: boolean;
  onExport: () => void;
  onCopy: () => void;
}) {
  return (
    <>
      <button
        type="button"
        aria-label={`导出“${title}”项目快照`}
        title="导出项目快照"
        disabled={exporting}
        onClick={onExport}
      >
        {exporting ? <LoadingScene /> : <Download aria-hidden />}
      </button>
      <button
        type="button"
        aria-label={copying ? `正在复制“${title}”的设计` : `复制“${title}”项目设计`}
        title={copying ? "正在复制项目设计…" : "复制项目设计（不含产出）"}
        aria-busy={copying}
        disabled={copyDisabled}
        onClick={onCopy}
      >
        {copying ? <LoadingScene /> : <Copy aria-hidden />}
      </button>
    </>
  );
}
