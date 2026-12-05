import {
  decideAssistantApproval,
  createAssistantApprovalTransport,
  type ApprovalOptions,
} from "@fpl/core-ui/assistant-ui";
import { fetchApiJson, requestApi } from "@platform/api/client";
import type { AccountSessionContext } from "@features/accounts";
export { approvalTarget } from "@fpl/core-ui/assistant-ui";

export const approvalTransport = createAssistantApprovalTransport({
  readJson: fetchApiJson,
  request: requestApi,
});

type Options = Omit<ApprovalOptions, "owner" | "transport"> & {
  session: AccountSessionContext;
};

/** The app supplies its original session transport; Core owns the approval flow. */
export function decideAmadeusApproval({ session, ...options }: Options) {
  return decideAssistantApproval({
    ...options,
    owner: session.me.user.id,
    transport: approvalTransport,
  });
}
