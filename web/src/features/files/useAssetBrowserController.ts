import { folderOptionLabel, isFolderWithin, pathToFolder } from "./folderPaths";
import { useTransferProgress } from "@fpl/transfer/react";
import {
  type FormEvent,
  useEffect,
  useLayoutEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import {
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { fetchApiBlob } from "@platform/api/client";
import { type SelectOption } from "@fpl/controls";
import {
  createFolder,
  deleteFolder,
  deleteManagedFile,
  getFiles,
  getFolders,
  patchFolder,
  patchManagedFile,
  uploadManagedFile,
  type ManagedFile,
  type MediaKind,
} from "@features/files/api";
import {
  type AssetViewMode,
  type FileEditor,
  type UploadItem,
  VIEW_KEY,
  fileDownloadName,
  stripOriginalExtension,
} from "@features/files/AssetBrowserParts";
import { useProjectAssetImport } from "./useAssetImports";
import { fileQueryKeys, invalidateFileScope } from "@features/files/queryKeys";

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
  const dialogTitleId = useId();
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
  const [editor, setEditor] = useState<FileEditor>(null);
  const [editorError, setEditorError] = useState("");
  const showImport = importSource === "cross-project";
  const canManage = !showImport;
  const browseAllCross = showImport && !browseProjectId;
  const sourceReady =
    !showImport ||
    browseAllCross ||
    sourceProjects.some((p) => p.id === browseProjectId);
  const sourceProjectId = showImport ? browseProjectId : projectId;
  const includeReferences = canManage;
  const mediaKindFilter = kind === "all" ? undefined : kind;
  const foldersQuery = useQuery({
    queryKey: fileQueryKeys.folders(sourceProjectId),
    queryFn: () => getFolders(sourceProjectId),
    enabled: sourceReady && !browseAllCross,
  });
  const filesQuery = useQuery({
    queryKey: fileQueryKeys.list({
      projectId: sourceProjectId,
      folderId,
      query,
      mediaKind: mediaKindFilter,
      sort,
      includeReferences,
    }),
    queryFn: () =>
      getFiles({
        projectId: sourceProjectId,
        folderId,
        query,
        mediaKind: mediaKindFilter,
        sort,
        includeReferences,
      }),
    enabled: sourceReady && !browseAllCross,
  });
  const crossFolderQueries = useQueries({
    queries: sourceProjects.map((project) => ({
      queryKey: fileQueryKeys.folders(project.id),
      queryFn: () => getFolders(project.id),
      enabled: browseAllCross && sourceReady,
    })),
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
    queries: crossFolderScopes.map((scope) => ({
      queryKey: fileQueryKeys.list({
        projectId: scope.projectId,
        folderId: scope.folderId,
        query,
        mediaKind: mediaKindFilter,
        sort,
        includeReferences: false,
      }),
      queryFn: () =>
        getFiles({
          projectId: scope.projectId,
          folderId: scope.folderId,
          query,
          mediaKind: mediaKindFilter,
          sort,
          includeReferences: false,
        }),
      enabled: browseAllCross && sourceReady,
    })),
  });
  const refresh = () => {
    if (active.current && canManage)
      void invalidateFileScope(client, projectId, { folders: true });
  };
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
    onError: (error) => {
      const message = error instanceof Error ? error.message : "操作失败";
      setEditorError(message);
      setNotice(message);
    },
  });
  const importing = useRef(false);
  const importFileToProject = (file: ManagedFile) => {
    if (
      !active.current ||
      !showImport ||
      !sourceReady ||
      importing.current ||
      act.isPending
    )
      return;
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
    importing.current = true;
    act.mutate(async () => {
      try {
        await imports.run(
          {
            sourceScope: "project",
            sourceProjectId: sourceId,
            assetIds: [file.id],
          },
          async (_, signal) => {
            await invalidateFileScope(client, projectId);
            if (!signal.aborted && active.current) onImported?.();
          },
        );
      } finally {
        importing.current = false;
      }
    });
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
  const moveTargetOptions = useMemo<SelectOption[]>(() => {
    if (!editor || !editor.kind.startsWith("move-")) return [];
    const available =
      editor.kind === "move-folder"
        ? folders.filter(
            (folder) => !isFolderWithin(folder, editor.folder.id, folders),
          )
        : folders;
    return [
      { value: "root", label: "根目录" },
      ...available.map((folder) => ({
        value: folder.id,
        label: folderOptionLabel(folder, folders),
      })),
    ];
  }, [editor, folders]);

  useEffect(() => {
    window.localStorage.setItem(VIEW_KEY, view);
  }, [view]);

  const openEditor = (next: Exclude<FileEditor, null>) => {
    setOpenMenu(undefined);
    setEditorError("");
    setEditor(next);
  };
  const closeEditor = () => {
    if (act.isPending) return;
    setEditor(null);
    setEditorError("");
  };
  const updateEditorName = (name: string) => {
    setEditor((current) => {
      if (
        !current ||
        !["create-folder", "rename-folder", "rename-file"].includes(
          current.kind,
        )
      )
        return current;
      return { ...current, name };
    });
  };
  const updateEditorTarget = (target: string) => {
    setEditor((current) => {
      if (
        !current ||
        (current.kind !== "move-folder" && current.kind !== "move-file")
      )
        return current;
      return { ...current, target };
    });
  };
  const submitEditor = (event?: FormEvent) => {
    event?.preventDefault();
    if (!editor || act.isPending) return;
    if (editor.kind === "create-folder") {
      const name = editor.name.trim();
      if (name) act.mutate(() => createFolder(name, sourceProjectId, folderId));
    } else if (editor.kind === "rename-folder") {
      const name = editor.name.trim();
      if (name && name !== editor.folder.name)
        act.mutate(() => patchFolder(editor.folder, { name }));
    } else if (editor.kind === "rename-file") {
      const name = stripOriginalExtension(editor.name, editor.file);
      if (
        name &&
        name !== stripOriginalExtension(editor.file.display_name, editor.file)
      )
        act.mutate(() => patchManagedFile(editor.file, { display_name: name }));
    } else if (editor.kind === "move-folder") {
      act.mutate(() =>
        patchFolder(
          editor.folder,
          editor.target === "root"
            ? { move_to_root: true }
            : { parent_id: editor.target },
        ),
      );
    } else if (editor.kind === "move-file") {
      act.mutate(() =>
        patchManagedFile(
          editor.file,
          editor.target === "root"
            ? { move_to_root: true }
            : { folder_id: editor.target },
        ),
      );
    } else if (editor.kind === "delete-folder") {
      act.mutate(() => deleteFolder(editor.folder));
    } else if (editor.kind === "delete-file") {
      act.mutate(() => deleteManagedFile(editor.file));
    }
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

  const editorTitle = editor
    ? {
        "create-folder": "新建文件夹",
        "rename-folder": "重命名文件夹",
        "rename-file": "重命名文件",
        "move-folder": "移动文件夹",
        "move-file": "移动文件",
        "delete-folder": "删除文件夹",
        "delete-file":
          editor.kind === "delete-file" && editor.file.is_reference
            ? "移除文件引用"
            : "删除文件",
      }[editor.kind]
    : "";
  const editorSubmitLabel = editor
    ? {
        "create-folder": "创建文件夹",
        "rename-folder": "保存名称",
        "rename-file": "保存名称",
        "move-folder": "确认移动",
        "move-file": "确认移动",
        "delete-folder": "确认删除",
        "delete-file":
          editor.kind === "delete-file" && editor.file.is_reference
            ? "移除引用"
            : "确认删除",
      }[editor.kind]
    : "";
  const editorSubmitDisabled = (() => {
    if (!editor) return true;
    if (editor.kind === "create-folder") return !editor.name.trim();
    if (editor.kind === "rename-folder")
      return !editor.name.trim() || editor.name.trim() === editor.folder.name;
    if (editor.kind === "rename-file")
      return (
        !stripOriginalExtension(editor.name, editor.file) ||
        stripOriginalExtension(editor.name, editor.file) ===
          stripOriginalExtension(editor.file.display_name, editor.file)
      );
    if (editor.kind === "move-folder")
      return editor.target === (editor.folder.parent_id ?? "root");
    if (editor.kind === "move-file")
      return editor.target === (editor.file.folder_id ?? "root");
    return false;
  })();
  return {
    transferProgress: activeTransferProgress,
    importFileToProject,
    fileInput,
    dialogTitleId,
    setFolderId,
    query,
    setQuery,
    kind,
    setKind,
    sort,
    setSort,
    view,
    notice,
    setNotice,
    uploads,
    setUploads,
    openMenu,
    setOpenMenu,
    previewFile,
    setPreviewFile,
    editor,
    editorError,
    foldersLoading,
    filesLoading,
    foldersFailed,
    filesFailed,
    act,
    upload,
    canManage,
    showImport,
    browseAllCross,
    sourceReady,
    files,
    childFolders,
    path,
    completedUploads,
    moveTargetOptions,
    setView,
    openEditor,
    closeEditor,
    updateEditorName,
    updateEditorTarget,
    submitEditor,
    uploadFiles,
    downloadFile,
    showContent,
    noMatches,
    editorTitle,
    editorSubmitLabel,
    editorSubmitDisabled,
  };
}
