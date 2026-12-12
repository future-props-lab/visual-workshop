import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { getScript, saveScript, scriptKey, type LibraryCardKind, type Script } from "./api";
import { scriptBindingTargets, setScriptCardBinding, type ScriptBindingTarget } from "./scriptCardBindings";

export function useScriptCardBinding(project: string | undefined, kind: LibraryCardKind, cardId: string) {
  const client = useQueryClient();
  const query = useQuery({
    queryKey: scriptKey(project ?? ""),
    queryFn: ({ signal }) => getScript(project!, signal),
    enabled: !!project && kind !== "storyboard",
    staleTime: 0,
  });
  // Capture the revision when editing begins. Refetches must not replace this draft.
  const [draft, setDraft] = useState<Script>();
  const current = draft ?? query.data;
  return {
    query,
    dirty: !!draft,
    targets: current ? scriptBindingTargets(current, kind) : [],
    change(targets: ScriptBindingTarget[], bind: boolean) {
      if (!current) return;
      setDraft(targets.reduce((value, target) => setScriptCardBinding(value, kind, cardId, target, bind), current));
    },
    async save(signal?: AbortSignal) {
      if (!project || !draft) return;
      try {
        signal?.throwIfAborted();
        const saved = await saveScript(project, draft, signal);
        signal?.throwIfAborted();
        client.setQueryData(scriptKey(project), saved);
        setDraft(undefined);
      } catch (failure) {
        signal?.throwIfAborted();
        await client.invalidateQueries({ queryKey: scriptKey(project) });
        throw failure;
      }
    },
    async reload() {
      if (project) {
        const result = await query.refetch();
        if (result.error) throw result.error;
      }
      setDraft(undefined);
    },
  };
}
