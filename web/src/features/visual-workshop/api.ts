import type { Field } from "@features/models/generation/modelInput";
import type { TransferOptions } from "@fpl/transfer";
import { getMe } from "@features/accounts/api";
import { ProjectUploadRecovery } from "@features/files/projectUploadRecovery";
import type { components } from "@generated/api";
import {
  api,
  fetchApiDownload,
  fetchApiJson,
  unwrap,
} from "@platform/api/client";

export type VisualWorkshopProject =
  components["schemas"]["VisualWorkshopProjectOut"];
export type VisualWorkshopProjectKind =
  components["schemas"]["VisualWorkshopProjectCreateIn"]["kind"];
export type VisualProjectSnapshotImport =
  components["schemas"]["VisualProjectSnapshotImportOut"];
type CanvasDocumentContract = components["schemas"]["VisualCanvasDocumentOut"];
export type VisualCanvasDocument = Omit<CanvasDocumentContract, "edges"> & {
  edges: VisualCanvasEdge[];
};
export type VisualCanvasGroup = components["schemas"]["VisualCanvasGroup"];
export type VisualCanvasNode = CanvasDocumentContract["nodes"][number];
type CanvasEdgeContract = CanvasDocumentContract["edges"][number];
export type VisualCanvasEdge = Omit<CanvasEdgeContract, "binding" | "purpose"> &
  Partial<Pick<CanvasEdgeContract, "binding" | "purpose">>;
export type VisualNodeOutput = components["schemas"]["VisualNodeOutputOut"];
export type VisualMaterialCategory =
  components["schemas"]["VisualMaterialCategory"];
type ModelDraftExtras = {
  model_parameter_memory?: Record<string, Record<string, unknown>>;
  omitted_asset_ids?: string[];
  model_parameters?: Record<string, unknown>;
};
export type VisualCanvasImageGenerationDraft =
  components["schemas"]["VisualCanvasImageGenerationDraft"] & ModelDraftExtras;
export type VisualCanvasVideoGenerationDraft =
  components["schemas"]["VisualCanvasVideoGenerationDraft"] & ModelDraftExtras;
export type VisualCanvasAudioGenerationDraft =
  components["schemas"]["VisualCanvasAudioGenerationDraft"] & ModelDraftExtras;
export type VisualCanvasGenerationDraft =
  | VisualCanvasImageGenerationDraft
  | VisualCanvasVideoGenerationDraft
  | VisualCanvasAudioGenerationDraft;
export type GenerationModelOption =
  components["schemas"]["GenerationModelOptionOut"] & {
    video_capabilities?: (components["schemas"]["VideoCapabilitiesOut"] & { max_reference_bytes?: number }) | null;
    parameter_fields?: Record<string, Field> | null;
    provider_kind?: string;
    icon?: string;
  };
export type GenerationOptions = Omit<
  components["schemas"]["GenerationOptionsOut"],
  "models"
> & { models: GenerationModelOption[] };
export type GenerationTask = components["schemas"]["GenerationTaskOut"];
export type GenerationTaskStatus = GenerationTask["status"];
export type GenerationBatch = components["schemas"]["GenerationBatchOut"];
export type GenerationBatchList =
  components["schemas"]["GenerationBatchListOut"];
export type ImageGenerationBatchInput =
  Omit<components["schemas"]["ImageGenerationBatchCreateIn"], "size"> & { size?: string; omitted_asset_ids?: string[] };
export type ImageCompositionInput =
  components["schemas"]["ImageCompositionCreateIn"];
export type ImageGenerationTaskInput =
  Omit<components["schemas"]["ImageGenerationTaskCreateIn"], "size"> & { size?: string; omitted_asset_ids?: string[] };
export type VideoGenerationTaskInput =
  Omit<components["schemas"]["VideoGenerationTaskCreateIn"], "duration"> & { duration?: number; model_parameters?: Record<string, unknown>; omitted_asset_ids?: string[] };
export type AudioGenerationTaskInput =
  components["schemas"]["AudioGenerationTaskCreateIn"];
export type GenerationTaskInput =
  | ImageGenerationTaskInput
  | VideoGenerationTaskInput
  | AudioGenerationTaskInput;
export async function getVisualWorkshopProjects(
  { signal }: { signal?: AbortSignal } = {},
) {
  return unwrap(await api.GET("/v1/visual-workshop/projects", { signal }));
}

export async function getVisualWorkshopProject(projectId: string) {
  return unwrap(
    await api.GET("/v1/visual-workshop/projects/{project_id}", {
      params: { path: { project_id: projectId } },
    }),
  );
}

export async function createVisualWorkshopProject(
  title: string,
  kind: VisualWorkshopProjectKind,
  operationId?: string,
) {
  return unwrap(
    await api.POST("/v1/visual-workshop/projects", {
      headers: operationId ? { "X-FPL-Operation-ID": operationId } : undefined,
      body: { title, kind },
    }),
  );
}

export async function patchVisualWorkshopProject(
  project: VisualWorkshopProject,
  changes: Partial<Pick<VisualWorkshopProject, "title" | "kind" | "status">>,
) {
  return unwrap(
    await api.PATCH("/v1/visual-workshop/projects/{project_id}", {
      params: { path: { project_id: project.id } },
      body: { ...changes, expected_revision: project.revision },
    }),
  );
}

export async function deleteVisualWorkshopProject(
  project: VisualWorkshopProject,
  body?: components["schemas"]["ProjectDeletionIn"],
) {
  return unwrap(
    await api.DELETE("/v1/visual-workshop/projects/{project_id}", {
      body,
      params: {
        path: { project_id: project.id },
        query: { expected_revision: project.revision },
      },
    }),
  );
}

export type ProjectDeletionImpact = components["schemas"]["ProjectDeletionImpact"];
export type ProjectDeletionChoice = components["schemas"]["ProjectDeletionIn"];

export async function getProjectDeletionImpact(project_id: string, signal?: AbortSignal) {
  return unwrap(await api.GET("/v1/visual-workshop/projects/{project_id}/deletion-impact", {
    params: { path: { project_id } }, signal,
  }));
}

export function exportVisualWorkshopProjectSnapshot(
  projectId: string,
  transfer: TransferOptions = {},
) {
  return fetchApiDownload(
    `/v1/visual-workshop/projects/${encodeURIComponent(projectId)}/snapshot`,
    transfer,
  );
}

export function importVisualWorkshopProjectSnapshot(
  file: File,
  transfer: TransferOptions = {},
) {
  const body = new FormData();
  body.append("file", file);
  return fetchApiJson<VisualProjectSnapshotImport>(
    "/v1/visual-workshop/projects/snapshot-imports",
    { ...transfer, method: "POST", body },
  );
}

export function openVisualWorkshopProjectFolder(projectId: string) {
  return fetchApiJson<components["schemas"]["ProjectFolderOpenOut"]>(
    `/v1/visual-workshop/projects/${encodeURIComponent(projectId)}/open-folder`,
    { method: "POST" },
  );
}

export async function copyVisualWorkshopProject(projectId: string, requestId: string) {
  return unwrap(await api.POST("/v1/visual-workshop/projects/{project_id}/copies", {
    params: { path: { project_id: projectId } },
    body: { request_id: requestId },
  }));
}

export async function getVisualCanvas(
  projectId: string,
  signal?: AbortSignal,
): Promise<VisualCanvasDocument> {
  return unwrap(
    await api.GET("/v1/visual-workshop/projects/{project_id}/canvas", {
      params: { path: { project_id: projectId } },
      signal,
    }),
  );
}

export function visualAssetDownloadPath(
  assetId: string,
  downloadName?: string,
) {
  const path = `/v1/files/${encodeURIComponent(assetId)}/download`;
  return downloadName
    ? `${path}?download_name=${encodeURIComponent(downloadName)}`
    : path;
}

export async function putVisualCanvas(
  projectId: string,
  nodes: VisualCanvasNode[],
  expectedRevision: number,
  edges: VisualCanvasEdge[] = [],
  categories?: VisualMaterialCategory[],
  groups?: VisualCanvasGroup[],
  projectCardIds?: string[],
): Promise<VisualCanvasDocument> {
  return unwrap(
    await api.PUT("/v1/visual-workshop/projects/{project_id}/canvas", {
      params: { path: { project_id: projectId } },
      body: {
        nodes,
        edges: edges.map((edge) => ({
          ...edge,
          binding: edge.binding ?? "final",
          purpose: edge.purpose ?? "reference",
        })),
        expected_revision: expectedRevision,
        categories,
        groups,
        project_card_ids: projectCardIds,
      },
    }),
  );
}

export async function getNodeOutputs(
  projectId: string,
  nodeId: string,
  page = 1,
) {
  return unwrap(
    await api.GET(
      "/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs",
      {
        params: {
          path: { project_id: projectId, node_id: nodeId },
          query: { page, page_size: 20 },
        },
      },
    ),
  );
}

export async function saveNodeOutput(
  projectId: string,
  nodeId: string,
  expectedRevision: number,
  value: { text?: string; asset_id?: string },
) {
  return unwrap(
    await api.POST(
      "/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs",
      {
        params: { path: { project_id: projectId, node_id: nodeId } },
        body: { expected_revision: expectedRevision, ...value },
      },
    ),
  );
}

export async function selectNodeFinalOutput(
  projectId: string,
  nodeId: string,
  outputId: string,
  expectedRevision: number,
) {
  return unwrap(
    await api.PUT(
      "/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/final-output",
      {
        params: { path: { project_id: projectId, node_id: nodeId } },
        body: { expected_revision: expectedRevision, output_id: outputId },
      },
    ),
  );
}

export function uploadNodeOutput(
  projectId: string,
  nodeId: string,
  file: File,
  expectedRevision: number,
  transfer: TransferOptions = {},
) {
  const body = new FormData();
  body.append("file", file);
  body.append("expected_revision", String(expectedRevision));
  return fetchApiJson<VisualCanvasDocument>(
    `/v1/visual-workshop/projects/${encodeURIComponent(projectId)}/nodes/${encodeURIComponent(nodeId)}/output-uploads`,
    { ...transfer, method: "POST", body },
  );
}

export async function getGenerationOptions(): Promise<GenerationOptions> {
  return unwrap(await api.GET("/v1/visual-workshop/generation-options"));
}

export async function createGenerationTask(
  projectId: string,
  body: GenerationTaskInput,
  operationId: string,
) {
  if (typeof operationId !== "string" || !/^[A-Za-z0-9_-]{1,128}$/.test(operationId)) throw new Error("生成请求编号无效。");
  return fetchApiJson<GenerationTask>(`/v1/visual-workshop/projects/${encodeURIComponent(projectId)}/generation-tasks`, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-FPL-Operation-ID": operationId },
    body: JSON.stringify(body),
  });
}

export async function createGenerationBatch(
  projectId: string,
  body: ImageGenerationBatchInput,
  operationId: string,
) {
  if (typeof operationId !== "string" || !/^[A-Za-z0-9_-]{1,128}$/.test(operationId)) throw new Error("生成请求编号无效。");
  return fetchApiJson<GenerationBatch>(`/v1/visual-workshop/projects/${encodeURIComponent(projectId)}/generation-batches`, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-FPL-Operation-ID": operationId },
    body: JSON.stringify(body),
  });
}

export async function createImageComposition(
  projectId: string,
  body: ImageCompositionInput,
) {
  return unwrap(
    await api.POST(
      "/v1/visual-workshop/projects/{project_id}/image-compositions",
      { params: { path: { project_id: projectId } }, body },
    ),
  );
}

export async function getGenerationBatch(batchId: string) {
  return unwrap(
    await api.GET("/v1/visual-workshop/generation-batches/{batch_id}", {
      params: { path: { batch_id: batchId } },
    }),
  );
}

export async function retryImageComposition(batchId: string) {
  return unwrap(
    await api.POST(
      "/v1/visual-workshop/generation-batches/{batch_id}/retry-composition",
      { params: { path: { batch_id: batchId } } },
    ),
  );
}

export async function getGenerationBatches(
  projectId?: string,
  page = 1,
  currentNodes = false,
) {
  return unwrap(
    await api.GET("/v1/visual-workshop/generation-batches", {
      params: {
        query: {
          project_id: projectId,
          page,
          page_size: 50,
          current_nodes: currentNodes,
        },
      },
    }),
  );
}

export async function getGenerationTasks(
  filters: {
    projectId?: string;
    canvasNodeId?: string;
    kind?: "image" | "video" | "audio";
    status?: GenerationTaskStatus;
    page?: number;
    pageSize?: number;
    currentNodes?: boolean;
  } = {},
) {
  return unwrap(
    await api.GET("/v1/visual-workshop/generation-tasks", {
      params: {
        query: {
          project_id: filters.projectId,
          canvas_node_id: filters.canvasNodeId,
          current_nodes: filters.currentNodes,
          kind: filters.kind,
          status: filters.status,
          page: filters.page ?? 1,
          page_size: filters.pageSize ?? 50,
        },
      },
    }),
  );
}

export async function getGenerationTask(taskId: string, signal?: AbortSignal) {
  return unwrap(
    await api.GET("/v1/visual-workshop/generation-tasks/{task_id}", {
      params: { path: { task_id: taskId } },
      signal,
    }),
  );
}

export async function retryGenerationMaterialization(taskId: string) {
  return unwrap(
    await api.POST(
      "/v1/visual-workshop/generation-tasks/{task_id}/retry-materialization",
      { params: { path: { task_id: taskId } } },
    ),
  );
}

export async function getNodeOutput(
  projectId: string,
  nodeId: string,
  outputId: string,
  signal?: AbortSignal,
) {
  return unwrap(
    await api.GET(
      "/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs/{output_id}",
      {
        signal,
        params: {
          path: { project_id: projectId, node_id: nodeId, output_id: outputId },
        },
      },
    ),
  );
}
export async function getOutputInputCandidates(projectId: string, nodeId: string, outputId: string) {
  return unwrap(await api.GET("/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs/{output_id}/input-candidates", {
    params: { path: { project_id: projectId, node_id: nodeId, output_id: outputId } },
  }));
}

export async function bindOutputInput(projectId: string, nodeId: string, outputId: string, taskId: string, revision: number) {
  return unwrap(await api.PUT("/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs/{output_id}/input-binding", {
    params: { path: { project_id: projectId, node_id: nodeId, output_id: outputId } },
    body: { generation_task_id: taskId, expected_revision: revision },
  }));
}
export async function deleteNodeOutput(
  projectId: string,
  nodeId: string,
  outputId: string,
  revision: number,
) {
  return unwrap(
    await api.DELETE(
      "/v1/visual-workshop/projects/{project_id}/nodes/{node_id}/outputs/{output_id}",
      {
        params: {
          path: { project_id: projectId, node_id: nodeId, output_id: outputId },
          query: { expected_revision: revision },
        },
      },
    ),
  );
}

export type MaterialUploadDestination = Pick<
  VisualCanvasNode,
  "category_id" | "group"
>;

const materialUploads = new ProjectUploadRecovery<VisualCanvasDocument>();

export async function uploadMaterialNode(
  projectId: string,
  file: File,
  revision: number,
  position: { x: number; y: number },
  destination?: MaterialUploadDestination,
  transfer: TransferOptions & Pick<RequestInit, "signal"> & { requestId?: string } = {},
  previs?: {
    request_id: string;
    scene_id: string;
    scene_revision: number;
    shot_number?: number;
    artifact_kind?: "frame" | "views" | "clip" | "previs";
    sha256: string;
  },
) {
  const form = new FormData();
  form.append("file", file);
  if (previs) form.append("previs", JSON.stringify(previs));
  form.append("expected_revision", String(revision));
  form.append("x", String(position.x));
  form.append("y", String(position.y));
  if (destination?.category_id)
    form.append("category_id", destination.category_id);
  if (destination?.group) form.append("group", destination.group);
  const owner = (await getMe()).user.id;
  const scope = JSON.stringify([
    String(import.meta.env.VITE_API_BASE || window.location.origin), owner,
    projectId, revision, position, destination ?? null, previs ?? null,
  ]);
  const path = `/v1/visual-workshop/projects/${encodeURIComponent(projectId)}/node-uploads`;
  const { requestId, ...options } = transfer;
  return materialUploads.run({
    file, scope, requestId,
    post: (id) => fetchApiJson<VisualCanvasDocument>(path, {
      ...options, method: "POST", body: form,
      headers: { "X-FPL-Operation-ID": id },
    }),
    receipt: async (id) => {
      const result = await fetchApiJson<{
        request_id: string; state: "pending" | "completed"; canvas?: VisualCanvasDocument;
      }>(`${path}/${encodeURIComponent(id)}`, { signal: options.signal });
      return { request_id: result.request_id, state: result.state, file: result.canvas };
    },
    verifyScope: async () => {
      if ((await getMe()).user.id !== owner)
        throw new Error("上传期间账号已切换，请在原账号核对画布上传回执。");
    },
  });
}

export async function cancelGenerationTask(
  taskId: string,
  expectedRevision: number,
) {
  return unwrap(
    await api.POST("/v1/visual-workshop/generation-tasks/{task_id}/cancel", {
      params: { path: { task_id: taskId } },
      body: { expected_revision: expectedRevision },
    }),
  );
}

export async function getVideoMediaInfo(assetId: string) {
  return unwrap(
    await api.GET("/v1/files/{asset_id}/media-info", {
      params: { path: { asset_id: assetId } },
    }),
  );
}
