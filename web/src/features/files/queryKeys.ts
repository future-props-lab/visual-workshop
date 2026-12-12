import type { QueryClient } from "@tanstack/react-query";
import type { FileListOptions } from "./api";

const scope = (projectId?: string) => projectId ?? "library";

export const fileQueryKeys = {
  preview: (id: string, revision: number) =>
    ["managed-files", "preview", id, revision] as const,
  files: (projectId?: string) => ["managed-files", scope(projectId)] as const,
  folders: (projectId?: string) =>
    ["managed-folders", scope(projectId)] as const,
  list: ({
    projectId,
    folderId,
    query = "",
    mediaKind,
    sort = "updated",
    includeReferences = Boolean(projectId),
  }: FileListOptions) =>
    [
      "managed-files",
      scope(projectId),
      folderId ?? "root",
      {
        query,
        mediaKind: mediaKind ?? "all",
        sort,
        includeReferences,
      },
    ] as const,
};

export async function invalidateFileScope(
  client: QueryClient,
  projectId?: string,
  options: { folders?: boolean } = {},
) {
  const invalidations: Promise<unknown>[] = [
    client.invalidateQueries({ queryKey: fileQueryKeys.files(projectId) }),
  ];
  if (options.folders) {
    invalidations.push(
      client.invalidateQueries({ queryKey: fileQueryKeys.folders(projectId) }),
    );
  }
  await Promise.all(invalidations);
}
