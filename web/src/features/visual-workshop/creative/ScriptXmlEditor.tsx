import { useLayoutEffect, useRef } from "react";
import { highlightScriptXml } from "./scriptXml";

/** A native, accessible text editor with an inert syntax/line-number layer. */
export function ScriptXmlEditor({ source, error, describedBy, readOnly, busy, onChange }: {
  source: string;
  error?: string;
  describedBy?: string;
  readOnly: boolean;
  busy: boolean;
  onChange: (value: string) => void;
}) {
  const input = useRef<HTMLTextAreaElement>(null);
  const gutter = useRef<HTMLDivElement>(null);
  const highlight = useRef<HTMLDivElement>(null);
  const lines = highlightScriptXml(source);
  function syncScroll() {
    if (!input.current || !gutter.current || !highlight.current) return;
    gutter.current.scrollTop = input.current.scrollTop;
    highlight.current.style.transform = `translateY(${-input.current.scrollTop}px)`;
  }
  useLayoutEffect(() => {
    const field = input.current, mirror = highlight.current, numbers = gutter.current;
    if (!field || !mirror || !numbers) return;
    function alignLines() {
      // clientWidth also accounts for the native vertical scrollbar.
      mirror!.style.width = `${field!.getBoundingClientRect().width - (field!.offsetWidth - field!.clientWidth)}px`;
      Array.from(mirror!.children).forEach((line, index) => {
        const number = numbers!.children[index] as HTMLElement | undefined;
        if (number) number.style.height = `${line.getBoundingClientRect().height}px`;
      });
      syncScroll();
    }
    alignLines();
    const observer = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(alignLines);
    observer?.observe(field);
    window.addEventListener("resize", alignLines);
    return () => { observer?.disconnect(); window.removeEventListener("resize", alignLines); };
  }, [source]);
  return <div className="script-xml-code">
    <div ref={gutter} className="script-xml-lines" aria-hidden="true">{lines.map((_, i) => <div key={i}>{i + 1}</div>)}</div>
    <div ref={highlight} className="script-xml-highlight" aria-hidden="true">{lines.map((line, i) => <div key={i}>{line.length
      ? line.map((token, j) => <span key={j} className={token.kind ? `xml-${token.kind}` : undefined}>{token.text}</span>)
      : "\u200b"}</div>)}</div>
    <textarea ref={input} className="script-xml-input" aria-label="当前镜头 XML 源码" aria-invalid={!!error}
      aria-describedby={describedBy} spellCheck={false} wrap="soft" autoCapitalize="off" autoCorrect="off"
      value={source} readOnly={readOnly} disabled={busy} onChange={event => onChange(event.target.value)} onScroll={syncScroll} />
  </div>;
}
