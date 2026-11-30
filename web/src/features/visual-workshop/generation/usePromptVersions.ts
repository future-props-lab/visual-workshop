import { useCallback, useEffect, useRef, useState } from "react";
import type { VisualCanvasGenerationDraft } from "../api";
import { emptyReferences, type InputReferences } from "./inputVersions";

export type PromptVersion = NonNullable<
  VisualCanvasGenerationDraft["prompt_versions"]
>[number];
export type PromptVersionState = {
  prompt: string;
  prompt_versions: PromptVersion[];
  active_prompt_version_id: string;
};

function fromDraft(
  draft?: VisualCanvasGenerationDraft | null,
): PromptVersionState {
  const versions = draft?.prompt_versions?.length
    ? draft.prompt_versions
    : [{ id: "v1", name: "v1", prompt: draft?.prompt ?? "" }];
  const active = draft?.active_prompt_version_id ?? versions[0].id;
  return {
    prompt: versions.find((version) => version.id === active)?.prompt ?? "",
    prompt_versions: versions,
    active_prompt_version_id: active,
  };
}

/** Refs publish edits synchronously, including blur and submit before React renders. */
export function usePromptVersions(
  draft: VisualCanvasGenerationDraft | null | undefined,
  onChange: (next: PromptVersionState, immediate: boolean) => void,
  options: {
    references?: () => InputReferences;
    restore?: (next: PromptVersionState, references: InputReferences) => Promise<void>;
  } = {},
) {
  const [state, setState] = useState(() => fromDraft(draft));
  const latest = useRef(state);
  const optionsRef = useRef(options);
  optionsRef.current = options;
  const [busy, setBusy] = useState(false);
  const pending = useRef(false);
  const [message, setMessage] = useState("");
  const [comparisonIds, setComparisonIds] = useState({ before: "", after: "" });
  const [comparing, setComparing] = useState(false);
  const change = useRef(onChange);
  change.current = onChange;
  const signature = JSON.stringify(fromDraft(draft));
  useEffect(() => {
    const next = JSON.parse(signature) as PromptVersionState;
    if (JSON.stringify(latest.current) === signature) return;
    latest.current = next;
    setState(next);
  }, [signature]);

  const read = useCallback(() => latest.current, []);
  const update = useCallback(
    (
      transform: (current: PromptVersionState) => PromptVersionState,
      immediate = false,
      notify = true,
    ) => {
      const next = transform(latest.current);
      if (next === latest.current) return;
      latest.current = next;
      setState(next);
      if (notify) change.current(next, immediate);
    },
    [],
  );
  const edit = useCallback(
    (prompt: string) =>
      update((current) => ({
        ...current,
        prompt,
        prompt_versions: current.prompt_versions.map((version) =>
          version.id === current.active_prompt_version_id
            ? { ...version, prompt }
            : version,
        ),
      })),
    [update],
  );
  const restore = async (next: PromptVersionState) => {
    if (pending.current) return;
    const captured = optionsRef.current.references?.();
    const currentId = latest.current.active_prompt_version_id;
    const target = next.prompt_versions.find(item => item.id === next.active_prompt_version_id)!;
    const legacy = target.references == null;
    const references = target.references ?? captured ?? emptyReferences();
    next = { ...next, prompt_versions: next.prompt_versions.map(version => {
      if (version.id === next.active_prompt_version_id) return { ...version, references };
      return version.id === currentId && captured ? { ...version, references: captured } : version;
    }) };
    pending.current = true;
    setBusy(true);
    setMessage(legacy ? "旧版引用历史未记录，沿用当前素材；本次保存后建立完整输入版本。" : "");
    setComparing(false);
    try {
      if (optionsRef.current.restore) await optionsRef.current.restore(next, references);
      else change.current(next, true);
      latest.current = next;
      setState(next);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "输入版本未保存，请先处理保存错误或冲突。");
    } finally {
      pending.current = false;
      setBusy(false);
    }
  };
  const select = (id: string) => {
    const current = latest.current;
    if (id === current.active_prompt_version_id) return;
    const version = current.prompt_versions.find(item => item.id === id);
    if (version) void restore({ ...current, active_prompt_version_id: id, prompt: version.prompt ?? "" });
  };
  const add = (copy = false) => {
    const current = latest.current;
    if (current.prompt_versions.filter(item => !item.id.startsWith("snapshot:")).length >= 20 || pending.current) return;
    const number = Math.max(0, ...current.prompt_versions.map(version => Number(/^v(\d+)$/.exec(version.name)?.[1] ?? 0))) + 1;
    const captured = optionsRef.current.references?.();
    const version: PromptVersion = { id: crypto.randomUUID(), name: `v${number}`, prompt: copy ? current.prompt : "",
      references: copy ? captured : emptyReferences(captured?.mode === "music" || captured?.mode === "sfx" ? captured.mode : "text") };
    void restore({ prompt: version.prompt, prompt_versions: [...current.prompt_versions, version], active_prompt_version_id: version.id });
  };
  const rename = (id: string, name: string) =>
    update(
      (current) => ({
        ...current,
        prompt_versions: current.prompt_versions.map((version) =>
          version.id === id ? { ...version, name: name.trim() } : version,
        ),
      }),
      true,
    );
  const remove = (id: string) => {
    const current = latest.current;
    if (current.prompt_versions.length <= 1 || pending.current) return;
    const index = current.prompt_versions.findIndex(item => item.id === id);
    if (index < 0) return;
    const versions = current.prompt_versions.filter(item => item.id !== id);
    if (id !== current.active_prompt_version_id) {
      update(value => ({ ...value, prompt_versions: versions }), true);
      return;
    }
    const active = versions[Math.min(index, versions.length - 1)];
    void restore({ prompt: active.prompt ?? "", prompt_versions: versions, active_prompt_version_id: active.id });
  };
  const activeIndex = state.prompt_versions.findIndex(version => version.id === state.active_prompt_version_id);
  const comparison = state.prompt_versions.find(version => version.id === comparisonIds.after)
    ?? state.prompt_versions[activeIndex];
  const baseline = state.prompt_versions.find(version => version.id === comparisonIds.before && version.id !== comparison?.id)
    ?? state.prompt_versions.slice(0, activeIndex).reverse().find(version => version.id !== comparison?.id)
    ?? state.prompt_versions.find(version => version.id !== comparison?.id);
  const startComparison = (before: string, after: string) => {
    const ids = latest.current.prompt_versions.map(version => version.id);
    if (before === after || !ids.includes(before) || !ids.includes(after)) return;
    setComparisonIds({ before, after });
    setComparing(true);
  };
  const selectComparison = (side: "before" | "after", id: string) => {
    const before = baseline?.id ?? "";
    const after = comparison?.id ?? "";
    // Selecting the opposite side swaps the pair without ever restoring a draft.
    startComparison(side === "before" ? id : id === before ? after : before,
      side === "after" ? id : id === after ? before : after);
  };
  return { ...state, read, update, edit, select, add, rename, remove, busy, message,
    comparing: comparing && state.prompt_versions.length > 1, setComparing,
    baseline, comparison, startComparison, selectComparison };
}
