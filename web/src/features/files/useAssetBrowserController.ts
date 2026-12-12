import { pathToFolder } from "./folderPaths";
import { useTransferProgress } from "@fpl/transfer/react";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { fetchApiBlob } from "@platform/api/client";
import type { FileEditor } from "./fileEditor";
import { fileDownloadName } from "./fileNames";
import {
  uploadManagedFile,
  type ManagedFile,
  type MediaKind,
} from "@features/files/api";
import { useProjectAssetImport } from "./useAssetImports";
import { fileQueries } from "./fileQueries";
import { invalidateFileScope } from "@features/files/queryKeys";

const VIEW_KEY = "fpl_file_browser_view";
type AssetViewMode = "grid" | "list";
export type UploadStatus = "queued" | "uploading" | "success" | "error";
export type UploadItem = {
  id: string;
  name: string;
  status: UploadStatus;
  error?: string;
};

export type AssetBrowserProps = {
  projectId: string;
  importSource?: "cross-project";
  browseProjectId?: string;
  onBrowseProjectIdChange?: (projectId: string) => void;
  sourceProjects?: Array<{ id: string; title: string }>;
  onImported?: () => void;
};

export function useAssetBrowserController({
  projectId,
  importSource,
  browseProjectId,
  sourceProjects = [],
  onImported,
}: AssetBrowserProps) {
  // The parent keys this browser by project and source. Stop queued work on exit.
  const active = useRef(false);
  useLayoutEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
    };
  }, []);
  const { run: runTransfer, progress: activeTransferProgress } =
    useTransferProgress();

  const client = useQueryClient();
  const imports = useProjectAssetImport(projectId);
  const fileInput = useRef<HTMLInputElement>(null);
  const [folderId, setFolderId] = useState<string>();
  const [query, setQuery] = useState("");
  const [kind, setKind] = useState<"all" | MediaKind>("all");
  const [sort, setSort] = useState<"updated" | "name">("updated");
  const [view, setView] = useState<AssetViewMode>(() =>
    window.localStorage.getItem(VIEW_KEY) === "list" ? "list" : "grid",
  );
  const [notice, setNotice] = useState("");
  const [uploads, setUploads] = useState<UploadItem[]>([]);
  const [openMenu, setOpenMenu] = useState<string>();
  const [previewFile, setPreviewFile] = useState<ManagedFile>();
  const [editor, setEditor] = useState<FileEditor | null>(null);
  const [editorError, setEditorError] = useState("");
  const showImport = importSource === "cross-project";
  const canManage = !showImport;
  const browseAllCross = showImport && !browseProjectId;
  const sourceReady =
    !showImport ||
    browseAllCross ||
    sourceProjects.some((p) => p.id === browseProjectId);
  const sourceProjectId = showImport ? browseProjectId : projectId;
  const filter = { query, mediaKind: kind === "all" ? undefined : kind, sort };
  const foldersQuery = useQuery({
    ...fileQueries.folders(sourceProjectId),
    enabled: sourceReady && !browseAllCross,
  });
  const filesQuery = useQuery({
    ...fileQueries.list({
      ...filter,
      projectId: sourceProjectId,
      folderId,
      includeReferences: canManage,
    }),
    enabled: sourceReady && !browseAllCross,
  });
  const crossFolderQueries = useQueries({
    queries: browseAllCross
      ? sourceProjects.map((project) => fileQueries.folders(project.id))
      : [],
  });
  const crossFolderScopes = useMemo(() => {
    if (!browseAllCross || !sourceReady) return [];
    return sourceProjects.flatMap((project, index) => {
      const foldersResult = crossFolderQueries[index];
      if (!foldersResult?.isSuccess) return [];
      return [
        undefined,
        ...foldersResult.data.items.map((folder) => folder.id),
      ].map((scopeFolderId) => ({
        projectId: project.id,
        folderId: scopeFolderId,
      }));
    });
  }, [browseAllCross, crossFolderQueries, sourceProjects, sourceReady]);
  const crossFileQueries = useQueries({
    queries: crossFolderScopes.map((scope) =>
      fileQueries.list({ ...filter, ...scope, includeReferences: false }),
    ),
  });
  const refresh = () => {
    if (active.current && canManage)
      void invalidateFileScope(client, projectId, { folders: true });
  };
  const submitting = useRef(false);
  const act = useMutation({
    mutationFn: async (operation: () => Promise<unknown>) =>
      active.current ? operation() : undefined,
    retry: false,
    onSuccess: () => {
      if (!active.current) return;
      setEditor(null);
      setEditorError("");
      setOpenMenu(undefined);
      refresh();
    },
    onSettled: () => {
      submitting.current = false;
    },
    onError: (error) => {
      if (!active.current) return;
      const message = error instanceof Error ? error.message : "操作失败";
      setEditorError(message);
      setNotice(message);
    },
  });
  const submit = (operation: () => Promise<unknown>) => {
    if (!active.current || submitting.current || act.isPending) return;
    submitting.current = true;
    act.mutate(operation);
  };
  const importFileToProject = (file: ManagedFile) => {
    if (!showImport || !sourceReady) return;
    const sourceId = browseProjectId || file.project_id;
    if (
      !sourceId ||
      sourceId === projectId ||
      !sourceProjects.some((p) => p.id === sourceId) ||
      (file.project_id && file.project_id !== sourceId)
    ) {
      setNotice("来源项目已变化，请重新选择文件。");
      return;
    }
    submit(() =>
      imports.run(
        {
          sourceScope: "project",
          sourceProjectId: sourceId,
          assetIds: [file.id],
        },
        async (_, signal) => {
          await invalidateFileScope(client, projectId);
          if (!signal.aborted && active.current) onImported?.();
        },
      ),
    );
  };
  const upload = useMutation({
    retry: false,
    mutationFn: async (files: File[]) => {
      let succeeded = 0;
      let failed = 0;
      for (const [index, file] of files.entries()) {
        if (!active.current) break;
        setUploads((current) =>
          current.map((entry, itemIndex) =>
            itemIndex === index ? { ...entry, status: "uploading" } : entry,
          ),
        );
        try {
          await runTransfer((onProgress) =>
            uploadManagedFile(file, projectId, folderId, undefined, {
              onProgress,
            }),
          );
          succeeded += 1;
          setUploads((current) =>
            current.map((entry, itemIndex) =>
              itemIndex === index
                ? { ...entry, status: "success", error: undefined }
                : entry,
            ),
          );
        } catch (error) {
          failed += 1;
          setUploads((current) =>
            current.map((entry, itemIndex) =>
              itemIndex === index
                ? {
                    ...entry,
                    status: "error",
                    error: error instanceof Error ? error.message : "上传失败",
                  }
                : entry,
            ),
          );
        }
      }
      return { succeeded, failed };
    },
    onSuccess: ({ succeeded, failed }) => {
      if (failed === 0) {
        setNotice(`已成功上传 ${succeeded} 个文件`);
        setUploads([]);
      } else if (succeeded === 0) {
        setNotice("文件上传失败，请查看下方原因");
        setUploads((current) =>
          current.filter((item) => item.status === "error"),
        );
      } else {
        setNotice(`已上传 ${succeeded} 个文件，${failed} 个失败`);
        setUploads((current) =>
          current.filter((item) => item.status === "error"),
        );
      }
    },
    onSettled: () => refresh(),
  });
  const folders = useMemo(
    () => (browseAllCross ? [] : (foldersQuery.data?.items ?? [])),
    [browseAllCross, foldersQuery.data?.items],
  );
  const files = useMemo(() => {
    if (!browseAllCross) return filesQuery.data?.items ?? [];
    const unique = new Map<string, ManagedFile>();
    crossFileQueries.forEach((fileQuery) =>
      fileQuery.data?.items.forEach((file) => unique.set(file.id, file)),
    );
    return [...unique.values()].sort((left, right) =>
      sort === "name"
        ? left.display_name.localeCompare(right.display_name, "zh-CN")
        : Date.parse(right.updated_at) - Date.parse(left.updated_at),
    );
  }, [browseAllCross, crossFileQueries, filesQuery.data?.items, sort]);
  const childFolders = useMemo(() => {
    if (browseAllCross) return [];
    const normalizedQuery = query.trim().toLocaleLowerCase("zh-CN");
    return folders
      .filter((folder) =>
        folderId ? folder.parent_id === folderId : folder.parent_id === null,
      )
      .filter(
        (folder) =>
          !normalizedQuery ||
          folder.name.toLocaleLowerCase("zh-CN").includes(normalizedQuery),
      )
      .sort((left, right) =>
        sort === "name"
          ? left.name.localeCompare(right.name, "zh-CN")
          : Date.parse(right.updated_at) - Date.parse(left.updated_at),
      );
  }, [browseAllCross, folderId, folders, query, sort]);
  const path = pathToFolder(folderId, folders);
  const foldersLoading = browseAllCross
    ? crossFolderQueries.some((item) => item.isLoading)
    : foldersQuery.isLoading;
  const filesLoading = browseAllCross
    ? crossFolderScopes.length > 0 &&
      crossFileQueries.some((item) => item.isLoading)
    : filesQuery.isLoading;
  const foldersFailed = browseAllCross
    ? crossFolderQueries.some((item) => item.isError)
    : foldersQuery.isError;
  const filesFailed = browseAllCross
    ? crossFileQueries.some((item) => item.isError)
    : filesQuery.isError;
  const completedUploads = uploads.filter(
    (item) => item.status === "success" || item.status === "error",
  ).length;
  useEffect(() => {
    window.localStorage.setItem(VIEW_KEY, view);
  }, [view]);

  const openEditor = (next: FileEditor) => {
    if (!canManage || submitting.current) return;
    setOpenMenu(undefined);
    setEditorError("");
    setEditor(next);
  };
  const closeEditor = () => {
    if (submitting.current || act.isPending) return;
    setEditor(null);
    setEditorError("");
  };
  const uploadFiles = (selectedFiles: FileList | null) => {
    if (
      !active.current ||
      !canManage ||
      !selectedFiles?.length ||
      upload.isPending
    )
      return;
    const selected = Array.from(selectedFiles);
    setNotice("");
    setUploads(
      selected.map((file, index) => ({
        id: `${file.name}-${file.size}-${file.lastModified}-${index}`,
        name: file.name,
        status: "queued",
      })),
    );
    upload.mutate(selected);
  };
  const downloadFile = async (file: ManagedFile) => {
    try {
      const blob = await runTransfer((onProgress) =>
        fetchApiBlob(`/v1/files/${file.id}/download`, { onProgress }),
      );
      if (!active.current) return;
      const url = URL.createObjectURL(blob);
      try {
        const anchor = document.createElement("a");
        anchor.href = url;
        anchor.download = fileDownloadName(file);
        anchor.click();
      } finally {
        URL.revokeObjectURL(url);
      }
    } catch (error) {
      setNotice(error instanceof Error ? error.message : "下载失败");
    }
  };
  const hasItems = childFolders.length > 0 || files.length > 0;
  const showContent = hasItems || canManage;
  const noMatches = !hasItems && Boolean(query.trim() || kind !== "all");

  return {
    transferProgress: activeTransferProgress,
    importFileToProject,
    fileInput,
    setFolderId,
    query,
    setQuery,
    kind,
    setKind,
    sort,
    setSort,
    view,
    notice,
    clearNotice: () => setNotice(""),
    uploads,
    clearUploads: () => setUploads([]),
    openMenu,
    setOpenMenu,
    previewFile,
    setPreviewFile,
    dialog:
      editor && canManage
        ? {
            initial: editor,
            projectId,
            folderId,
            folders,
            editorError,
            pending: act.isPending,
            onClose: closeEditor,
            onConfirm: submit,
          }
        : null,
    loading: foldersLoading || filesLoading,
    failed: foldersFailed || filesFailed,
    pending: act.isPending,
    uploading: upload.isPending,
    canManage,
    showImport,
    browseAllCross,
    sourceReady,
    files,
    childFolders,
    path,
    completedUploads,
    setView,
    openEditor,
    uploadFiles,
    downloadFile,
    showContent,
    noMatches,
  };
}
