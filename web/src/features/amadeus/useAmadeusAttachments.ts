import { requestApi } from "@platform/api/client";
import {
  useConversationAttachments,
  type ConversationAttachmentSelection,
} from "@fpl/core-ui/assistant-ui";
/** App transport adds its own session, CSRF and editor-save headers. */
export function useAmadeusAttachments(
  owner: string,
  conversations: ConversationAttachmentSelection,
  keepModelSelection: (id: string) => void,
  setError: (message: string) => void,
) {
  return useConversationAttachments({
    owner,
    conversations,
    keepModelSelection,
    setError,
    request: requestApi,
  });
}
