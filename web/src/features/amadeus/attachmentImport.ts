import { fetchApiJson } from "@platform/api/client";
import type { Reference, WorkFile } from "./protocol";

export {conversationFileUrl, clipboardAttachments} from "@fpl/core-ui/assistant-model";

export async function importConversationFile(
  conversationId: string,
  file: File,
): Promise<Reference> {
  const form = new FormData();
  form.append("upload", file, file.name);
  const result = await fetchApiJson<WorkFile>(
    `/v1/amadeus/conversations/${conversationId}/imports`,
    { method: "POST", body: form },
  );
  return {
    id: `file:${result.name}`,
    application: "会话文件",
    name: result.name,
    value: `${Math.ceil(result.bytes / 1024)} KiB`,
    source: "imports",
  };
}
