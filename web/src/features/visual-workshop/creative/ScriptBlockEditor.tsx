import { useEffect, useRef, useState } from "react";
import {
  ArrowDown,
  ArrowUp,
  FileText,
  GripVertical,
  MessageSquare,
  Music2,
  Plus,
  Trash2,
  Volume2,
} from "lucide-react";
import { CustomSelect } from "@shared/ui/CustomSelect";
import { ConfirmDialog } from "@shared/ui/ConfirmDialog";
import type { ScriptBlock } from "./api";
import {
  blockKinds,
  blockPrefix,
  newBlock,
  withBlockBoundaries,
} from "./scriptBlocks";

export function ScriptBlockEditor({
  blocks,
  busy,
  readOnly,
  onChange,
  onSelection,
  locate,
}: {
  blocks: ScriptBlock[];
  busy: boolean;
  readOnly: boolean;
  onChange: (blocks: ScriptBlock[]) => void;
  onSelection: (start: number, end: number) => void;
  locate?: { start: number; end: number };
}) {
  const [active, setActive] = useState("");
  const [deleting, setDeleting] = useState("");
  const dragging = useRef("");
  const lastLocated = useRef("");
  const root = useRef<HTMLDivElement>(null);
  const offsets = blocks.map((_, i) =>
    blocks
      .slice(0, i)
      .reduce((n, b) => n + b.text.length + b.separator.length, 0),
  );
  useEffect(() => {
    if (!locate) return;
    const position = `${locate.start}:${locate.end}`;
    if (lastLocated.current === position) return;
    lastLocated.current = position;
    const index = blocks.findIndex(
      (b, i) =>
        locate.start >= offsets[i] && locate.start < offsets[i] + b.text.length,
    );
    const block = blocks[index];
    if (!block) return;
    const field = root.current?.querySelector<HTMLTextAreaElement>(
      `textarea[data-block-id="${block.id}"]`,
    );
    if (field) {
      setActive(block.id);
      field.focus();
      const shift = offsets[index] + blockPrefix(block).length;
      field.setSelectionRange(
        Math.max(0, locate.start - shift),
        Math.max(0, locate.end - shift),
      );
      field.scrollIntoView({ block: "nearest" });
    }
  }, [locate]);
  function patch(id: string, changes: Partial<ScriptBlock>) {
    onChange(blocks.map((b) => (b.id === id ? { ...b, ...changes } : b)));
  }
  function insert(index: number) {
    const b = newBlock();
    const next = [...blocks];
    next.splice(index, 0, b);
    onChange(withBlockBoundaries(next));
    setActive(b.id);
    requestAnimationFrame(() =>
      root.current
        ?.querySelector<HTMLTextAreaElement>(
          `textarea[data-block-id="${b.id}"]`,
        )
        ?.focus(),
    );
  }
  function move(id: string, to: number) {
    if (to < 0 || to >= blocks.length) return;
    const next = [...blocks];
    const from = next.findIndex((b) => b.id === id);
    if (from < 0) return;
    next.splice(to, 0, next.splice(from, 1)[0]);
    onChange(withBlockBoundaries(next));
  }
  const icons = {
    narrative: FileText,
    dialogue: MessageSquare,
    sound: Volume2,
    music: Music2,
  };
  return (
    <div className="script-block-list" ref={root} aria-label="镜头 Block 列表">
      {blocks.map((block, i) => {
        const Icon = icons[block.kind];
        const prefix = blockPrefix(block);
        const speakerName = block.speaker_name || prefix.replace(/[：:]\s*$/, "").trim();
        return (
          <div className="script-block-row" key={block.id}>
            <div className="script-block-rail">
              <button
                aria-label={`拖动 Block ${i + 1}`}
                draggable={!busy && !readOnly}
                disabled={busy || readOnly}
                onDragStart={() => {
                  dragging.current = block.id;
                }}
                onDragEnd={() => {
                  dragging.current = "";
                }}
              >
                <GripVertical size={15} />
              </button>
              <span>{String(i + 1).padStart(2, "0")}</span>
            </div>
            <article
              className={`script-block kind-${block.kind}${active === block.id ? " is-active" : ""}`}
              onFocus={() => setActive(block.id)}
              onDragOver={(e) => {
                if (dragging.current && !busy && !readOnly) e.preventDefault();
              }}
              onDrop={(e) => {
                e.preventDefault();
                if (!busy && !readOnly && dragging.current)
                  move(dragging.current, i);
                dragging.current = "";
              }}
            >
              <header>
                <span className="block-type">
                  <Icon size={15} />
                  {readOnly ? (
                    blockKinds.find((k) => k.value === block.kind)?.label
                  ) : (
                    <CustomSelect
                      ariaLabel={`Block ${i + 1} 类型`}
                      value={block.kind}
                      options={[...blockKinds]}
                      disabled={busy}
                      onChange={(kind) =>
                        patch(block.id, { kind: kind as ScriptBlock["kind"] })
                      }
                    />
                  )}
                </span>
                {!readOnly && (
                  <div className="block-actions">
                    <button
                      aria-label={`上移 Block ${i + 1}`}
                      disabled={busy || i === 0}
                      onClick={() => move(block.id, i - 1)}
                    >
                      <ArrowUp size={14} />
                    </button>
                    <button
                      aria-label={`下移 Block ${i + 1}`}
                      disabled={busy || i === blocks.length - 1}
                      onClick={() => move(block.id, i + 1)}
                    >
                      <ArrowDown size={14} />
                    </button>
                    <button
                      aria-label={`删除 Block ${i + 1}`}
                      disabled={busy}
                      onClick={() => setDeleting(block.id)}
                    >
                      <Trash2 size={14} />
                    </button>
                  </div>
                )}
              </header>
              {block.kind === "dialogue" && (
                <div className="block-speaker">
                  <span className="script-speaker-label" title={speakerName}>
                    {readOnly ? <span>{speakerName || "未指定角色"}</span> : (
                      <input
                        aria-label={`Block ${i + 1} 角色名`}
                        placeholder="角色名"
                        value={speakerName}
                        maxLength={24}
                        disabled={busy}
                        onChange={event => {
                          const name = event.target.value;
                          const dialogue = block.text.slice(prefix.length);
                          patch(block.id, {
                            speaker_name: name,
                            text: name ? `${name}：${dialogue}` : dialogue,
                          });
                        }}
                      />
                    )}
                  </span>
                </div>
              )}
              {readOnly ? (
                <p>{block.text.slice(prefix.length)}</p>
              ) : (
                <textarea
                  data-block-id={block.id}
                  aria-label={`Block ${i + 1} 内容`}
                  value={block.text.slice(prefix.length)}
                  disabled={busy}
                  rows={Math.max(
                    1,
                    Math.ceil(block.text.slice(prefix.length).length / 42),
                  )}
                  onChange={(e) =>
                    patch(block.id, { text: prefix + e.target.value })
                  }
                  onSelect={(e) => {
                    const t = e.currentTarget;
                    if (t.selectionEnd > t.selectionStart)
                      onSelection(
                        offsets[i] + prefix.length + t.selectionStart,
                        offsets[i] + prefix.length + t.selectionEnd,
                      );
                  }}
                />
              )}
            </article>
            {!readOnly && (
              <button
                className="block-insert"
                aria-label={`在 Block ${i + 1} 后插入`}
                disabled={busy}
                onClick={() => insert(i + 1)}
              >
                <Plus size={12} />
              </button>
            )}
          </div>
        );
      })}
      {!readOnly && (
        <button
          className="creative-quiet block-add"
          disabled={busy}
          onClick={() => insert(blocks.length)}
        >
          <Plus size={16} />
          添加 Block
        </button>
      )}
      {!blocks.length && readOnly && (
        <p className="creative-feedback">此镜头暂无内容。</p>
      )}
      <ConfirmDialog
        open={!!deleting}
        title="删除这张 Block？"
        description="从当前草稿移除，保存后生效。"
        confirmLabel="删除"
        confirmDisabled={busy}
        onCancel={() => setDeleting("")}
        onConfirm={() => {
          onChange(blocks.filter((b) => b.id !== deleting));
          setDeleting("");
        }}
      />
    </div>
  );
}
