import { requestApi } from "@platform/api/client";
import { importConversationAttachment } from "@fpl/core-ui/assistant-ui";
export {
  conversationFileUrl,
  clipboardAttachments,
} from "@fpl/core-ui/assistant-model";
export const importConversationFile = (conversationId: string, file: File) =>
  importConversationAttachment(requestApi, conversationId, file);
