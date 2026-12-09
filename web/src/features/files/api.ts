import { getMe } from "@features/accounts/api";
import { ProjectUploadRecovery, type ProjectUploadReceipt } from "./projectUploadRecovery";
import { createUploadTransfer } from "@platform/api/transfer";
import { type TransferOptions } from "@platform/api/transfer";
import type { components } from "@generated/api";
import {
  api,
  fetchApiDownload,
  fetchApiJson,
  requestApi,
  unwrap,
} from "@platform/api/client";

export type ManagedFile = components["schemas"]["VisualAssetOut"];
export type ManagedFolder = components["schemas"]["VisualAssetFolderOut"];
export type MediaKind = ManagedFile["media_kind"];
export type FilePreview = components["schemas"]["FilePreviewOut"];

/** Availability is independent of preview rendering or media decoding. */
export async function checkFileAvailability(assetId: string, signal?: AbortSignal) {
  await requestApi(`/v1/files/${encodeURIComponent(assetId)}/content`, { method: "HEAD", signal });
}

export async function getFilePreview(assetId: string, signal?: AbortSignal) {
  return unwrap(
    await api.GET("/v1/files/{asset_id}/preview", {
      params: { path: { asset_id: assetId } },
      signal,
    }),
  );
}
export type StorageLayoutStatus =
  components["schemas"]["StorageLayoutStatusOut"];
export type StorageLayoutMigration =
  components["schemas"]["StorageLayoutMigrationOut"];

export async function getFolders(projectId?: string) {
  return unwrap(
    await api.GET("/v1/file-folders", {
      params: { query: { project_id: projectId } },
    }),
  );
}

export async function createFolder(
  name: string,
  projectId?: string,
  parentId?: string,
) {
  return unwrap(
    await api.POST("/v1/file-folders", {
      body: {
        name,
        scope: projectId ? "project" : "library",
        project_id: projectId,
        parent_id: parentId,
      },
    }),
  );
}

export async function patchFolder(
  folder: ManagedFolder,
  changes: { name?: string; parent_id?: string; move_to_root?: boolean },
) {
  return unwrap(
    await api.PATCH("/v1/file-folders/{folder_id}", {
      params: { path: { folder_id: folder.id } },
      body: {
        ...changes,
        move_to_root: changes.move_to_root ?? false,
        expected_revision: folder.revision,
      },
    }),
  );
}

export async function deleteFolder(folder: ManagedFolder) {
  return unwrap(
    await api.DELETE("/v1/file-folders/{folder_id}", {
      params: {
        path: { folder_id: folder.id },
        query: { expected_revision: folder.revision },
      },
    }),
  );
}

export async function getFiles(options: {
  projectId?: string;
  folderId?: string;
  query?: string;
  mediaKind?: MediaKind;
  sort?: "updated" | "name";
  includeReferences?: boolean;
}) {
  return unwrap(
    await api.GET("/v1/files", {
      params: {
        query: {
          project_id: options.projectId,
          folder_id: options.folderId,
          query: options.query,
          media_kind: options.mediaKind,
          sort: options.sort,
          include_references: options.includeReferences,
          include_svg: true,
        },
      },
    }),
  );
}

const projectUploads = new ProjectUploadRecovery<ManagedFile>();

export async function uploadManagedFile(
  file: File,
  projectId?: string,
  folderId?: string,
  displayName?: string,
  transfer: TransferOptions & { requestId?: string } = {},
) {
  const post = async (requestId: string) => {
    const uploadTransfer = createUploadTransfer(transfer.onProgress);
    return unwrap(
      await api.POST("/v1/files", {
        fetch: uploadTransfer.fetch,
        headers: { "X-FPL-Operation-ID": requestId },
        body: {
          upload: file as unknown as string,
          project_id: projectId,
          folder_id: folderId,
          display_name: displayName,
        },
        bodySerializer(body) {
          const form = new FormData();
          form.set("upload", file);
          if (body.project_id) form.set("project_id", body.project_id);
          if (body.folder_id) form.set("folder_id", body.folder_id);
          if (body.display_name?.trim())
            form.set("display_name", body.display_name.trim());
          return uploadTransfer.capture(form);
        },
      }),
    );
  };
  if (!projectId) return post(transfer.requestId || crypto.randomUUID());
  const current = await getMe();
  const owner = current.user.id;
  const base = String(import.meta.env.VITE_API_BASE || window.location.origin);
  const scope = JSON.stringify([base, owner, projectId, folderId ?? null, displayName ?? null]);
  return projectUploads.run({
    file, scope, requestId: transfer.requestId, post,
    receipt: (id) => fetchApiJson<ProjectUploadReceipt<ManagedFile>>(
      `/v1/file-uploads/${encodeURIComponent(id)}?project_id=${encodeURIComponent(projectId)}`,
    ),
    verifyScope: async () => {
      if ((await getMe()).user.id !== owner)
        throw new Error("上传期间账号已切换，请在原账号核对上传回执。");
    },
  });
}

export async function patchManagedFile(
  file: ManagedFile,
  changes: {
    display_name?: string;
    folder_id?: string;
    move_to_root?: boolean;
  },
) {
  if (file.is_reference && file.project_id && file.reference_id) {
    return unwrap(
      await api.PATCH(
        "/v1/visual-workshop/projects/{project_id}/asset-references/{reference_id}",
        {
          params: {
            path: {
              project_id: file.project_id,
              reference_id: file.reference_id,
            },
          },
          body: {
            ...changes,
            move_to_root: changes.move_to_root ?? false,
            expected_revision: file.revision,
          },
        },
      ),
    );
  }
  return unwrap(
    await api.PATCH("/v1/files/{asset_id}", {
      params: { path: { asset_id: file.id } },
      body: {
        ...changes,
        move_to_root: changes.move_to_root ?? false,
        expected_revision: file.revision,
      },
    }),
  );
}

export async function deleteManagedFile(file: ManagedFile) {
  if (file.is_reference && file.project_id && file.reference_id) {
    return unwrap(
      await api.DELETE(
        "/v1/visual-workshop/projects/{project_id}/asset-references/{reference_id}",
        {
          params: {
            path: {
              project_id: file.project_id,
              reference_id: file.reference_id,
            },
            query: { expected_revision: file.revision },
          },
        },
      ),
    );
  }
  return unwrap(
    await api.DELETE("/v1/files/{asset_id}", {
      params: {
        path: { asset_id: file.id },
        query: { expected_revision: file.revision },
      },
    }),
  );
}

export async function importFile(projectId: string, assetId: string) {
  return unwrap(
    await api.POST(
      "/v1/visual-workshop/projects/{project_id}/asset-references",
      {
        params: { path: { project_id: projectId } },
        body: { asset_id: assetId },
      },
    ),
  );
}

export async function importManagedFiles(
  projectId: string,
  options:
    | { sourceScope: "library"; assetIds: string[] }
    | { sourceScope: "project"; sourceProjectId: string; assetIds: string[] },
) {
  return unwrap(
    await api.POST("/v1/visual-workshop/projects/{project_id}/asset-imports", {
      params: { path: { project_id: projectId } },
      body: {
        source_scope: options.sourceScope,
        source_project_id:
          options.sourceScope === "project"
            ? options.sourceProjectId
            : undefined,
        asset_ids: options.assetIds,
      },
    }),
  );
}

export async function importLibraryAssets(options: {
  sourceProjectId: string;
  assetIds: string[];
  folderId?: string;
  displayNames?: Record<string, string>;
}) {
  return unwrap(
    await api.POST("/v1/file-library/asset-imports", {
      body: {
        source_project_id: options.sourceProjectId,
        asset_ids: options.assetIds,
        folder_id: options.folderId,
        display_names: options.displayNames ?? {},
      },
    }),
  );
}

export async function getStorageLayoutStatus() {
  return unwrap(await api.GET("/v1/file-storage/layout"));
}

export async function migrateStorageLayout(limit = 50) {
  return unwrap(
    await api.POST("/v1/file-storage/layout/migrate", {
      params: { query: { limit } },
    }),
  );
}

export async function openLibraryFolder() {
  return unwrap(await api.POST("/v1/file-storage/open-folder"));
}

export type LibraryFolderImportResult = {
  created_folders: number;
  created_files: number;
  skipped: Array<{ path: string; code: string; message: string }>;
};

export async function exportLibraryFolderArchive(
  folderId?: string,
  transfer: TransferOptions = {},
) {
  const query = folderId ? `?folder_id=${encodeURIComponent(folderId)}` : "";
  return fetchApiDownload(`/v1/file-library/folder-exports${query}`, transfer);
}

export async function importLibraryFolderArchive(
  archive: File,
  parentFolderId?: string,
  transfer: TransferOptions = {},
) {
  const form = new FormData();
  form.set("archive", archive);
  if (parentFolderId) form.set("parent_folder_id", parentFolderId);
  return fetchApiJson<LibraryFolderImportResult>(
    "/v1/file-library/folder-archive-imports",
    { ...transfer, method: "POST", body: form },
  );
}

export async function importLibraryFolderEntries(
  entries: Array<{ file: File; relativePath: string }>,
  parentFolderId?: string,
  transfer: TransferOptions = {},
) {
  const form = new FormData();
  for (const entry of entries) {
    form.append("files", entry.file);
    form.append("relative_paths", entry.relativePath);
  }
  if (parentFolderId) form.set("parent_folder_id", parentFolderId);
  return fetchApiJson<LibraryFolderImportResult>(
    "/v1/file-library/folder-entry-imports",
    { ...transfer, method: "POST", body: form },
  );
}
