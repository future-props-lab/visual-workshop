import { useRef } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useProjectAction } from "@fpl/project-library/management";
import {
  upsertProject,
  type ProjectCollection,
} from "@fpl/project-library/collection";
import { copyVisualWorkshopProject, type VisualWorkshopProject } from "../api";
import { visualWorkshopQueryKeys } from "../queryKeys";

export function useProjectCopy(
  owner: string | null,
  setNotice: (message: string) => void,
  onCopied: () => void,
) {
  const client = useQueryClient();
  const requests = useRef(new Map<string, string>());
  const queryKey = visualWorkshopQueryKeys.projects;
  return useProjectAction(
    { owner, queryKey },
    {
      mutationFn: async (source: VisualWorkshopProject) => {
        const key = `project-copy:${owner ?? "local"}:${source.id}`;
        let requestId = requests.current.get(key);
        if (!requestId) {
          try {
            requestId = sessionStorage.getItem(key) ?? undefined;
          } catch {
            /* Storage unavailable. */
          }
          requestId ??= crypto.randomUUID();
          requests.current.set(key, requestId);
          try {
            sessionStorage.setItem(key, requestId);
          } catch {
            /* Retain the in-memory receipt. */
          }
        }
        setNotice(
          `正在复制“${source.title}”的设计和输入素材，不包含产出。大项目可能需要一些时间。`,
        );
        const result = await copyVisualWorkshopProject(source.id, requestId);
        return { key, requestId, result };
      },
      onSuccess: ({
        key,
        requestId,
        result: { project, warnings, copy_scope },
      }) => {
        if (requests.current.get(key) === requestId)
          requests.current.delete(key);
        try {
          if (sessionStorage.getItem(key) === requestId)
            sessionStorage.removeItem(key);
        } catch {
          /* Storage unavailable. */
        }
        client.setQueryData<ProjectCollection<VisualWorkshopProject>>(
          queryKey,
          (current) => upsertProject(current, project),
        );
        const message =
          copy_scope === "full"
            ? `已恢复此前完成的完整副本“${project.title}”；再次复制将仅复制项目设计。`
            : `已复制为“${project.title}”，未携带产出。`;
        setNotice(
          [message, ...(warnings ?? []).map((item) => item.message)].join(" "),
        );
        onCopied();
        void client.invalidateQueries({ queryKey });
      },
      onError: (error) =>
        setNotice(
          error instanceof Error ? error.message : "操作失败，请稍后重试。",
        ),
    },
  );
}
