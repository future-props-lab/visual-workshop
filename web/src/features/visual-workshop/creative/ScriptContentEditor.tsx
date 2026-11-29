import { useEffect, useId, useState, type ComponentProps } from "react";
import { CodeXml, Copy, LayoutList, ListFilter } from "lucide-react";
import { ScriptBlockEditor } from "./ScriptBlockEditor";
import { formatScriptXml, parseScriptBlocksXml, scriptBlocksXml } from "./scriptXml";
import { ScriptXmlEditor } from "./ScriptXmlEditor";
import "./script-xml.css";

export type ScriptXmlDraft = { source: string; error: string; blockIds?: string[] };
type Props = ComponentProps<typeof ScriptBlockEditor> & {
  xmlDraft?: ScriptXmlDraft;
  onXmlDraftChange: (draft?: ScriptXmlDraft) => void;
};

export function ScriptContentEditor({ xmlDraft, onXmlDraftChange, ...props }: Props) {
  const [mode, setMode] = useState(xmlDraft ? "xml" : "visual");
  const [copyMessage, setCopyMessage] = useState("");
  const id = useId();
  const source = xmlDraft?.source ?? scriptBlocksXml(props.blocks);
  const error = xmlDraft?.error;
  useEffect(() => {
    if (props.locate && !error) setMode("visual");
  }, [props.locate?.start, props.locate?.end]);
  function edit(value: string) {
    const blockIds = xmlDraft?.blockIds ?? props.blocks.map(block => block.id);
    try {
      const blocks = parseScriptBlocksXml(value, props.blocks, blockIds);
      props.onChange(blocks);
      onXmlDraftChange({ source: value, error: "", blockIds });
    } catch (failure) {
      onXmlDraftChange({ source: value, error: failure instanceof Error ? failure.message : "XML 无法解析。", blockIds });
    }
  }
  return <div className="script-content-editor">
    <div className="script-content-toolbar">
      <div className="script-content-tabs" role="tablist" aria-label="镜头内容形式">
        {(["visual", "xml"] as const).map(value => <button key={value} type="button" role="tab"
          id={`${id}-${value}`} aria-controls={`${id}-panel`} aria-selected={mode === value}
          tabIndex={mode === value ? 0 : -1}
          disabled={value === "visual" && !!error}
          onKeyDown={event => {
            const next = event.key === "Home" ? "visual" : event.key === "End" ? "xml"
              : event.key === "ArrowLeft" || event.key === "ArrowRight" ? mode === "visual" ? "xml" : "visual" : undefined;
            if (!next || next === "visual" && error) return;
            event.preventDefault();
            setMode(next);
            setCopyMessage("");
            document.getElementById(`${id}-${next}`)?.focus();
          }}
          onClick={() => { setMode(value); setCopyMessage(""); }}>
          {value === "visual" ? <LayoutList size={14} /> : <CodeXml size={14} />}
          {value === "visual" ? "可视化" : "XML 源码"}
          {value === "xml" && error ? <span className="script-xml-error-dot" aria-label="源码有错误" /> : null}
        </button>)}
      </div>
      {mode === "visual" && props.settings && !props.readOnly && <small className="script-mention-hint">输入 @ 插入设定 · 点击标签切换</small>}
      {mode === "xml" && <div className="script-xml-actions">
        {!props.readOnly && <button type="button" className="creative-quiet script-xml-format" disabled={props.busy || !!error}
          onClick={() => edit(formatScriptXml(source))}><ListFilter size={14} />格式化</button>}
        <button type="button" className="creative-quiet script-xml-copy" onClick={async () => {
        try { await navigator.clipboard.writeText(source); setCopyMessage("已复制 XML"); }
        catch { setCopyMessage("复制失败，请选择源码后复制。"); }
      }}><Copy size={14} />复制 XML</button></div>}
    </div>
    <div role="tabpanel" id={`${id}-panel`} aria-labelledby={`${id}-${mode}`}>
      {mode === "visual" ? <ScriptBlockEditor {...props} /> : <>
        <p className="script-xml-hint">当前镜头内容 · narrative 叙述 / dialogue 对白 / monologue 内心独白（speaker 为角色名）/ sound 音效 / music 音乐。id 为段落短编号，修改或排序时保留，新增段落可省略。{!props.readOnly && "有效修改自动同步，点击“保存剧本”保存。"}</p>
        <ScriptXmlEditor source={source} error={error} describedBy={error ? `${id}-error` : undefined}
          readOnly={props.readOnly} busy={props.busy} onChange={edit} />
      </>}
    </div>
    {error && <div className="script-xml-error" role="alert" id={`${id}-error`}>
      <span>XML 尚未同步：{error} 源码草稿已保留，请修正后保存。</span>
      {!props.readOnly && <button type="button" disabled={props.busy} onClick={() => onXmlDraftChange(undefined)}>还原为当前内容</button>}
    </div>}
    {copyMessage && <span className="script-xml-status" role="status">{copyMessage}</span>}
  </div>;
}
