import { useLayoutEffect, useMemo } from "react";
import {
  useAccountId,
  useAccountPermission,
} from "@platform/auth/AccountAccess";
import { importManagedFiles, type AssetImport, type ManagedFile } from "./api";

// A new access period gets a new signal. Operation IDs survive a temporary
// revocation for the same owner and mounted destination, never an account change.
export function useAssetWriteScope(destination: string, readOnly = false) {
  const owner = useAccountId();
  const canWrite = useAccountPermission("content.write");
  const enabled = !!owner && canWrite && !readOnly;
  const requests = useMemo(
    () => new Map<string, string>(),
    [owner, destination],
  );
  const period = useMemo<{ signal?: AbortSignal }>(
    () => ({}),
    [owner, destination, enabled],
  );
  useLayoutEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    period.signal = controller.signal;
    return () => controller.abort();
  }, [period, enabled]);
  return useMemo(
    () => ({
      owner,
      signal() {
        if (!period.signal || period.signal.aborted)
          throw new Error("账号或写入权限已变化，请重新选择素材。");
        return period.signal;
      },
      operation(key: string) {
        const id = requests.get(key) ?? crypto.randomUUID();
        requests.set(key, id);
        return id;
      },
      complete: (key: string) => requests.delete(key),
    }),
    [owner, period, requests],
  );
}

// Library → project keeps the source ID as a reference. Both other directions
// require a new independent original, returned in the submitted order.
export function checkAssetReceipt(
  items: ManagedFile[],
  ids: string[],
  project: string | null,
  references = false,
) {
  const invalid = () =>
    new Error("复制回执与所选素材不符，请核对目标文件后重试。");
  if (!Array.isArray(items) || !ids.length || items.length !== ids.length)
    throw invalid();
  const seen = new Set(ids);
  for (const [i, file] of items.entries()) {
    if (
      typeof file?.id !== "string" ||
      !file.id.trim() ||
      file.project_id !== project ||
      file.is_reference !== references
    )
      throw invalid();
    if (references) {
      if (file.id !== ids[i] || file.source !== "library" || !file.reference_id)
        throw invalid();
    } else {
      if (
        file.source !== (project ? "project" : "library") ||
        seen.has(file.id) ||
        file.folder_id !== null
      )
        throw invalid();
      seen.add(file.id);
    }
  }
}

export function useProjectAssetImport(projectId: string) {
  const scope = useAssetWriteScope(projectId, !projectId);
  return useMemo(() => {
    const confirmed = new Map<string, ManagedFile[]>();
    const pending = new Set<string>();
    return {
      signal: scope.signal,
      async run(
        input: AssetImport,
        accept: (
          items: ManagedFile[],
          signal: AbortSignal,
        ) => void | Promise<void>,
      ) {
        const signal = scope.signal();
        const key = JSON.stringify([
          input.sourceScope,
          input.sourceScope === "project" && input.sourceProjectId,
          input.assetIds,
        ]);
        if (pending.has(key)) return;
        pending.add(key);
        try {
          let items = confirmed.get(key);
          if (!items) {
            const result = await importManagedFiles(projectId, input, {
              operationId: scope.operation(key),
              signal,
            });
            signal.throwIfAborted();
            checkAssetReceipt(
              result?.items,
              input.assetIds,
              projectId,
              input.sourceScope === "library",
            );
            items = result.items;
            confirmed.set(key, items);
          }
          // A failed board/drag attachment is retried without importing a second copy.
          await accept(items, signal);
          if (signal.aborted) return;
          confirmed.delete(key);
          scope.complete(key);
        } finally {
          pending.delete(key);
        }
      },
    };
  }, [projectId, scope]);
}
