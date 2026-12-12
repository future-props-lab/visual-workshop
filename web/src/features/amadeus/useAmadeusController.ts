import {
  createWorkshopAssistant,
  executionControls,
} from "@fpl/assistant-runtime/workshop";
import { ApiError, fetchApiJson, requestApi } from "@platform/api/client";
import { APPLICATION_DEFINITIONS } from "@features/applications";
import { getAgents } from "@features/code-agents";
import { useAmadeusBridge } from "./PageContext";

export const useAmadeusController = createWorkshopAssistant(
  {
    service: import.meta.env.VITE_FPL_SERVICE,
    fetchApiJson,
    requestApi,
    getAgents,
    apiError: (error) => (error instanceof ApiError ? error : undefined),
  },
  {
    useBridge: useAmadeusBridge,
    applications: APPLICATION_DEFINITIONS,
    previewMode: "media",
    approvalControls: executionControls,
  },
);
