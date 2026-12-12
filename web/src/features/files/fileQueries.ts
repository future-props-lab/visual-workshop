import { queryOptions } from "@tanstack/react-query";
import { getFiles, getFolders, type FileListOptions } from "./api";
import { fileQueryKeys } from "./queryKeys";

export const fileQueries = {
  folders(projectId?: string) {
    return queryOptions({
      queryKey: fileQueryKeys.folders(projectId),
      queryFn: ({ signal }) => getFolders(projectId, signal),
    });
  },
  list(options: FileListOptions) {
    return queryOptions({
      queryKey: fileQueryKeys.list(options),
      queryFn: ({ signal }) => getFiles(options, signal),
    });
  },
};
