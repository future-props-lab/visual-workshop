import { createAmadeusController } from "@fpl/assistant-runtime";
import { ApiError, fetchApiJson, requestApi } from "@platform/api/client";
import { getAgents } from "@features/code-agents";
import { selectedProjectContexts, useProjectSelection } from "./projectScope";
import { mergeReferences } from "./elementReferences";
import { useAmadeusBridge } from "./PageContext";
import { approvalTarget, useApproval } from "./approval";
import { useAmadeusAttachments } from "./useAmadeusAttachments";
import { groupConversations } from "./conversationGroups";

export const useAmadeusController = createAmadeusController(
  {
    service: import.meta.env.VITE_FPL_SERVICE,
    fetchApiJson,
    requestApi,
    getAgents,
    approvalTarget,
    mergeReferences,
    apiError: (error) => (error instanceof ApiError ? error : undefined),
  },
  {
    useBridge: useAmadeusBridge,
    useApproval,
    useAttachments: useAmadeusAttachments,
    projects: { useProjectSelection, selectedProjectContexts },
    groupConversations,
  },
);
