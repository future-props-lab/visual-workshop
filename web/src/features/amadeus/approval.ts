import {
  decideAssistantApproval,
  createAssistantApprovalTransport,
  useAssistantActionExecution,
} from "@fpl/core-ui/assistant-ui";
import type {
  ActionLookup,
  ApprovalDecision,
  ConversationBridge,
} from "@fpl/assistant-runtime";
import { fetchApiJson, requestApi } from "@platform/api/client";
export { approvalTarget } from "@fpl/core-ui/assistant-ui";

const transport = createAssistantApprovalTransport({
  readJson: fetchApiJson,
  request: requestApi,
});

export function useApproval(
  owner: string,
  bridge: Pick<ConversationBridge, "publishAmadeusMutation">,
) {
  const execution = useAssistantActionExecution(owner, transport);
  return {
    activeActionRef: execution.activeActionRef,
    decide: (decision: ApprovalDecision) =>
      decideAssistantApproval({
        ...decision,
        owner,
        bridge,
        execution,
        transport,
      }),
    controls: (lookup: ActionLookup) => ({
      actionExecution: execution.state,
      cancelApproval: async (actionId: string) => {
        const scope = lookup(actionId);
        if (scope) await execution.cancel(scope);
      },
    }),
  };
}
