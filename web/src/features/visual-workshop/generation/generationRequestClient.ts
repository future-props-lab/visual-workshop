import { fetchApiJson } from "@platform/api/client";
import type { GenerationRequestReceipt } from "./generationRequest";
export function getGenerationRequest<T>(requestId: string): Promise<GenerationRequestReceipt<T>> {
  if (typeof requestId !== "string" || !/^[A-Za-z0-9_-]{1,128}$/.test(requestId)) return Promise.reject(new Error("原生成请求编号无效。"));
  return fetchApiJson(`/v1/visual-workshop/generation-requests/${encodeURIComponent(requestId)}`);
}
