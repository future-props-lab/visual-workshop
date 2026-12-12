import { useMemo } from "react";
import {
  useQueries,
  useQuery,
  type UseQueryResult,
} from "@tanstack/react-query";
import type { getFiles, MediaKind } from "./api";
import { fileQueries } from "./fileQueries";

function combinePages(
  pages: UseQueryResult<Awaited<ReturnType<typeof getFiles>>>[],
) {
  return {
    items: pages.flatMap((page) => page.data?.items ?? []),
    loading: pages.some((page) => page.isLoading),
    failed: pages.some((page) => page.isError),
    ready: pages.every((page) => page.isSuccess && !page.isFetching),
    retry: pages.map((page) => page.refetch),
  };
}

// A list without folder_id covers only the root. Cached pages can be shown
// while refreshing, but only a complete index can invalidate a selection.
export function useProjectFileIndex(
  projectId: string,
  options: {
    mediaKind?: MediaKind;
    enabled?: boolean;
    staleTime?: number;
  } = {},
) {
  const { mediaKind, enabled = true, ...cache } = options;
  const folders = useQuery({
    ...fileQueries.folders(projectId),
    enabled,
    ...cache,
  });
  const folderIds = enabled
    ? [undefined, ...(folders.data?.items.map((folder) => folder.id) ?? [])]
    : [];
  const pages = useQueries({
    queries: folderIds.map((folderId) => ({
      ...fileQueries.list({
        projectId,
        folderId,
        mediaKind,
        includeReferences: true,
      }),
      enabled: !folders.isLoading,
      ...cache,
    })),
    combine: combinePages,
  });
  const byId = useMemo(
    () => new Map(pages.items.map((item) => [item.id, item])),
    [pages.items],
  );
  return {
    byId,
    loading: folders.isLoading || pages.loading,
    failed: folders.isError || pages.failed,
    ready: enabled && folders.isSuccess && !folders.isFetching && pages.ready,
    refetch() {
      void folders.refetch();
      pages.retry.forEach((retry) => void retry());
    },
  };
}
