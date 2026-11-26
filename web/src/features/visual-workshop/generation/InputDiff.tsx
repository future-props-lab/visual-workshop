import { useMemo, useState, type CSSProperties } from "react";
import { Images, TextAlignStart, ChevronDown } from "lucide-react";
import { PromptVersionControls } from "./PromptVersionControls";
import { useQueries, useQuery } from "@tanstack/react-query";
import { getFiles } from "@features/files";
import { ImagePreview } from "@shared/ui/ImagePreview";
import { getNodeOutput } from "../api";
import type { CanvasReferenceContext } from "./generationDrawerTypes";
import type { usePromptVersions } from "./usePromptVersions";
import type { InputReferences } from "./inputVersions";
import { promptDiff, referenceDiff, referenceChangeLabel, type InputDiffRow, type ReferenceDiffRow, type ReferenceEntry } from "./inputDiffModel";
import "./input-diff.css";

type Versions = NonNullable<ReturnType<typeof usePromptVersions>>;
function Head() {
  return <div className="input-diff-head" aria-hidden="true"><span><i className="before" />左侧版本</span><span><i className="after" />右侧版本</span></div>;
}

function PromptDiffRow({ row }: { row: InputDiffRow }) {
  return <div className="input-diff-row">
    {(["before", "after"] as const).map(side => <div key={side} className={`input-diff-cell ${row.changed ? side : ""}`}>
      <span className="input-diff-line-number" aria-hidden="true" data-line-number={row[`${side}Line`]} title={row[`${side}Line`] == null ? undefined : `${side === "before" ? "左侧" : "右侧"}第 ${row[`${side}Line`]} 行`}>{row[`${side}Line`]}</span>
      <span className="input-diff-sign" aria-label={row.changed && row[side] != null ? side === "before" ? "移除" : "新增" : undefined}>{row.changed && row[side] != null ? side === "before" ? "−" : "+" : ""}</span>
      <pre>{row[`${side}Tokens`].map((token, j) => token.changed ? <mark key={j}>{token.text}</mark> : token.text)}</pre>
    </div>)}
  </div>;
}

export function InputPromptDiff({ versions }: { versions: Versions }) {
  const [onlyChanges, setOnlyChanges] = useState(true);
  const after = versions.comparison?.prompt ?? "";
  const rows = useMemo(() => promptDiff(versions.baseline?.prompt ?? "", after), [versions.baseline?.prompt, after]);
  const groups = useMemo(() => {
    const result: { folded: boolean; rows: typeof rows }[] = [];
    for (const row of rows) {
      const folded = onlyChanges && !row.changed;
      const previous = result.at(-1);
      if (folded && previous?.folded) previous.rows.push(row);
      else result.push({ folded, rows: [row] });
    }
    return result;
  }, [rows, onlyChanges]);
  return <section className="input-prompt-diff" aria-label="提示词双栏差异，只读" style={{ "--diff-line-digits": Math.max(2, String(rows.length).length) } as CSSProperties}>
    <div className="input-diff-section-bar"><span className="input-diff-section-title"><TextAlignStart size={14} />提示词<small>{rows.filter(row => row.changed).length} 处变化</small></span>
      <label className="input-diff-filter"><input type="checkbox" checked={onlyChanges} onChange={event => setOnlyChanges(event.target.checked)} />仅显示变化</label></div>
    <Head />
    <div className="input-diff-text" tabIndex={0}>
      {groups.map((group, index) => {
        return group.folded
        ? <details className="input-diff-fold" key={index}><summary><ChevronDown size={12} />展开 {group.rows.length} 行未变化内容</summary>{group.rows.map((row, i) => <PromptDiffRow row={row} key={i} />)}</details>
        : <PromptDiffRow row={group.rows[0]} key={index} />;
      })}
      {!after && !versions.baseline?.prompt && <small>两个版本的提示词均为空。</small>}
    </div>
  </section>;
}

export function InputReferenceDiff({ versions, current, context, projectId }: {
  versions: Versions; current: InputReferences; context?: CanvasReferenceContext; projectId: string;
}) {
  const [onlyChanges, setOnlyChanges] = useState(true);
  // Only the active editor has live references. Missing historical data stays unknown.
  const baseline = versions.baseline?.id === versions.active_prompt_version_id ? current : versions.baseline?.references;
  const after = versions.comparison?.id === versions.active_prompt_version_id ? current : versions.comparison?.references;
  const sourceKinds = useMemo(() => Object.fromEntries((context?.nodes ?? []).map(node => [node.id, node.kind])), [context?.nodes]);
  const rows = useMemo(() => baseline && after ? referenceDiff(baseline, after, sourceKinds) : [], [baseline, after, sourceKinds]);
  const changedRows = rows.filter(row => row.changed || row.moved);
  const visibleRows = onlyChanges ? changedRows : rows;
  // Matching tracks identity; display order belongs to each version. In the
  // full view, compare actual slots rather than appending unmatched additions.
  const columns = {
    before: visibleRows.filter(row => row.before).sort((a, b) => a.before!.position - b.before!.position),
    after: visibleRows.filter(row => row.after).sort((a, b) => a.after!.position - b.after!.position),
  };
  const files = useQuery({ queryKey: ["input-diff-files", projectId], queryFn: () => getFiles({ projectId, includeReferences: true }), staleTime: 30000 });
  const entries = rows.flatMap(row => [row.before, row.after]).filter((item): item is ReferenceEntry => Boolean(item));
  const linked = entries.filter(item => item.sourceId);
  const outputs = useQueries({ queries: linked.map(item => {
    const output = item.outputId ?? context?.nodes.find(node => node.id === item.sourceId)?.final_output_id;
    return { queryKey: ["input-diff-output", projectId, item.sourceId, output],
      queryFn: () => getNodeOutput(projectId, item.sourceId!, output!), enabled: Boolean(output) };
  }) });
  const render = (row: ReferenceDiffRow | undefined, side: "before" | "after") => {
    const entry = row?.[side];
    if (!row || !entry) return <span className="input-diff-placeholder" aria-label="此侧无引用">无对应素材</span>;
    const { changed, moved } = row;
    const source = context?.nodes.find(node => node.id === entry.sourceId);
    const index = linked.indexOf(entry);
    const output = index >= 0 ? outputs[index] : undefined;
    const id = entry.assetId ?? output?.data?.asset_id ?? (!entry.outputId && source?.kind !== "text" ? source?.asset_id : undefined);
    const file = files.data?.items.find(item => item.id === id);
    const title = entry.label || source?.title || file?.display_name || (files.isPending || output?.isPending ? "素材读取中…" : "原引用不可用");
    return <span className={`input-diff-reference ${moved ? "moved" : changed ? side : ""}`}>
      {changed && <b className="input-diff-sign" aria-label={moved ? "引用位置变化" : side === "before" ? "替换前" : "替换后"}>{moved ? "↔" : side === "before" ? "−" : "+"}</b>}
      {id && (file?.media_kind === "image" || file?.media_kind === "video" || entry.kind === "image")
        ? <ImagePreview interactive={false} src={`/v1/files/${id}/thumbnail`} alt={title} size={320} />
        : <span className="input-diff-kind">{source?.kind === "text" ? "文" : file?.media_kind === "audio" || entry.kind === "audio" ? "♫" : "↗"}</span>}
      <span><span className="input-diff-slot" title={`引用顺序：第 ${entry.position} 位`}>{entry.slot}<span> · 第 {entry.position} 位</span></span><strong title={title}>{title}</strong><small>{entry.details}{output?.data?.version ? ` v${output.data.version}` : ""}</small>
        {changed && <small className={`input-diff-change-label ${moved ? "moved" : side}`}>{referenceChangeLabel(row)}</small>}
        {output?.isError && <small>原输出不可用，引用记录已保留</small>}</span>
    </span>;
  };
  const changedRules = baseline && after && JSON.stringify([baseline.reference_subjects, baseline.legacy_subject, baseline.mode]) !== JSON.stringify([after.reference_subjects, after.legacy_subject, after.mode]);
  const rules = (refs: InputReferences | null | undefined) => {
    const modes: Record<string, string> = { text: "文字输入", image: "图片输入", frames: "首尾帧", reference: "全能参考", music: "音乐参考", sfx: "音效输入" };
    return <div><span>引用方式：{modes[refs?.mode ?? ""] ?? "图片参考"}</span>
      {refs?.legacy_subject && <small>对象绑定：{refs.legacy_subject}</small>}
      <small>主体绑定：{Object.keys(refs?.reference_subjects ?? {}).length}项（对应素材见上方）</small></div>;
  };
  return <><PromptVersionControls versions={versions} /><section className="input-reference-diff" aria-label="引用素材双栏差异，只读">
    <div className="input-diff-section-bar"><span className="input-diff-section-title"><Images size={14} />引用素材{baseline && after && <small>{changedRows.length} 项变化</small>}</span>
      {baseline && after && rows.length > 0 && <label className="input-diff-filter"><input type="checkbox" aria-label="仅显示素材变化" checked={onlyChanges} onChange={event => setOnlyChanges(event.target.checked)} />仅显示变化</label>}
    </div>
    <Head />
    {!baseline || !after ? <p className="input-diff-legacy">{[!baseline && versions.baseline?.name, !after && versions.comparison?.name].filter(Boolean).join("、")}：旧版引用历史未记录，无法确认素材差异。</p>
      : !rows.length ? <small>两个版本均未选择引用素材。</small>
      : !visibleRows.length ? <p className="input-diff-legacy">引用素材相同，可取消勾选查看全部引用。</p>
      : onlyChanges ? <div className="input-diff-reference-list input-diff-reference-columns">
        {(["before", "after"] as const).map(side => <div className="input-diff-reference-column" key={side}>
          {columns[side].map(row => <div className={`input-diff-asset-card ${row.moved ? "moved" : side}`} key={row[side]!.key}>
            {render(row, side)}
          </div>)}
          {!visibleRows.some(row => row[side]) && <span className="input-diff-placeholder">此侧无素材变化</span>}
        </div>)}
      </div>
      : <div className="input-diff-reference-list">{Array.from({ length: Math.max(columns.before.length, columns.after.length) }, (_, i) => <div className="input-diff-row" key={i}>
        <div className="input-diff-cell">{render(columns.before[i], "before")}</div>
        <div className="input-diff-cell">{render(columns.after[i], "after")}</div>
      </div>)}</div>}
    {changedRules && <details className="input-diff-rules"><summary>引用用途或主体绑定有变化</summary><div className="input-diff-row">
      {[baseline, after].map((refs, i) => <div className="input-diff-cell" key={i}>{rules(refs)}</div>)}
    </div></details>}
  </section></>;
}
