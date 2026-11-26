import { useMemo, useState } from "react";
import { useQueries, useQuery } from "@tanstack/react-query";
import { getFiles } from "@features/files";
import { ImagePreview } from "@shared/ui/ImagePreview";
import { getNodeOutput } from "../api";
import type { CanvasReferenceContext } from "./generationDrawerTypes";
import type { usePromptVersions } from "./usePromptVersions";
import type { InputReferences } from "./inputVersions";
import { promptDiff, referenceDiff, type ReferenceEntry } from "./inputDiffModel";
import "./input-diff.css";

type Versions = NonNullable<ReturnType<typeof usePromptVersions>>;
function Head({ versions }: { versions: Versions }) {
  const active = versions.prompt_versions.find(item => item.id === versions.active_prompt_version_id);
  return <div className="input-diff-head"><span>替换前 · {versions.baseline?.name}</span><span>替换后 · {active?.name}</span></div>;
}

export function InputPromptDiff({ versions }: { versions: Versions }) {
  const [onlyChanges, setOnlyChanges] = useState(false);
  const rows = useMemo(() => promptDiff(versions.baseline?.prompt ?? "", versions.prompt), [versions.baseline?.prompt, versions.prompt]);
  return <section className="input-prompt-diff" aria-label="提示词双栏差异，只读">
    <Head versions={versions} />
    <div className="input-diff-text-options"><label><input type="checkbox" checked={onlyChanges} onChange={event => setOnlyChanges(event.target.checked)} />仅显示变化</label><span>只读对比</span></div>
    <div className="input-diff-text" tabIndex={0}>
      {rows.map((row, index) => onlyChanges && !row.changed
        ? <details className="input-diff-fold" key={index}><summary>展开未变化内容</summary><pre>{row.before}</pre></details>
        : <div className="input-diff-row" key={index}>
          {(["before", "after"] as const).map(side => <div key={side} className={`input-diff-cell ${row.changed ? side : ""}`}>
            {row.changed && row[side] != null && <span className="input-diff-sign" aria-label={side === "before" ? "移除" : "新增"}>{side === "before" ? "−" : "+"}</span>}
            <pre>{row[`${side}Tokens`].map((token, j) => token.changed ? <mark key={j}>{token.text}</mark> : token.text)}</pre>
          </div>)}
        </div>)}
      {!versions.prompt && !versions.baseline?.prompt && <small>两个版本的提示词均为空。</small>}
    </div>
  </section>;
}

export function InputReferenceDiff({ versions, current, context, projectId }: {
  versions: Versions; current: InputReferences; context?: CanvasReferenceContext; projectId: string;
}) {
  const baseline = versions.baseline?.references;
  const rows = useMemo(() => baseline ? referenceDiff(baseline, current) : [], [baseline, current]);
  const files = useQuery({ queryKey: ["input-diff-files", projectId], queryFn: () => getFiles({ projectId, includeReferences: true }), staleTime: 30000 });
  const entries = rows.flatMap(row => [row.before, row.after]).filter((item): item is ReferenceEntry => Boolean(item));
  const linked = entries.filter(item => item.sourceId);
  const outputs = useQueries({ queries: linked.map(item => {
    const output = item.outputId ?? context?.nodes.find(node => node.id === item.sourceId)?.final_output_id;
    return { queryKey: ["input-diff-output", projectId, item.sourceId, output],
      queryFn: () => getNodeOutput(projectId, item.sourceId!, output!), enabled: Boolean(output) };
  }) });
  const render = (entry: ReferenceEntry | undefined, changed: boolean, side: "before" | "after", moved: boolean) => {
    if (!entry) return <span className="input-diff-placeholder" aria-label="此侧无引用">—</span>;
    const source = context?.nodes.find(node => node.id === entry.sourceId);
    const index = linked.indexOf(entry);
    const output = index >= 0 ? outputs[index] : undefined;
    const id = entry.assetId ?? output?.data?.asset_id ?? (!entry.outputId && source?.kind !== "text" ? source?.asset_id : undefined);
    const file = files.data?.items.find(item => item.id === id);
    const title = entry.label || source?.title || file?.display_name || (files.isPending || output?.isPending ? "素材读取中…" : "原引用不可用");
    return <span className={`input-diff-reference ${changed ? side : ""}`}>
      {changed && <b className="input-diff-sign" aria-label={side === "before" ? "替换前" : "替换后"}>{side === "before" ? "−" : "+"}</b>}
      {id && (file?.media_kind === "image" || file?.media_kind === "video" || entry.kind === "image")
        ? <ImagePreview interactive={false} src={`/v1/files/${id}/thumbnail`} alt={title} size={320} />
        : <span className="input-diff-kind">{source?.kind === "text" ? "文" : file?.media_kind === "audio" || entry.kind === "audio" ? "♫" : "↗"}</span>}
      <span><strong>{title}</strong><small>{entry.details}{output?.data?.version ? ` v${output.data.version}` : ""}{moved ? " · 顺序变化" : ""}</small>
        {output?.isError && <small>原输出不可用，引用记录已保留</small>}</span>
    </span>;
  };
  const changedRules = baseline && JSON.stringify([baseline.reference_subjects, baseline.legacy_subject, baseline.mode]) !== JSON.stringify([current.reference_subjects, current.legacy_subject, current.mode]);
  return <section className="input-reference-diff" aria-label="引用素材双栏差异，只读">
    <Head versions={versions} />
    {!baseline ? <p className="input-diff-legacy">旧版引用历史未记录，无法确认素材差异。</p>
      : !rows.length ? <small>两个版本均未选择引用素材。</small>
      : <div className="input-diff-reference-list">{rows.map((row, i) => <div className="input-diff-row" key={i}>
        <div className="input-diff-cell">{render(row.before, row.changed, "before", row.moved)}</div>
        <div className="input-diff-cell">{render(row.after, row.changed, "after", row.moved)}</div>
      </div>)}</div>}
    {changedRules && <details className="input-diff-rules"><summary>引用用途或主体绑定有变化</summary><div className="input-diff-row">
      {[baseline, current].map((refs, i) => <pre key={i}>{JSON.stringify({ mode: refs?.mode, subjects: refs?.reference_subjects, legacy: refs?.legacy_subject }, null, 2)}</pre>)}
    </div></details>}
  </section>;
}
