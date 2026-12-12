import { api, unwrap } from "@platform/api/client";

export const getAgents = async ({ signal }: { signal?: AbortSignal } = {}) =>
  unwrap(await api.GET("/v1/code-agents", { signal }));
