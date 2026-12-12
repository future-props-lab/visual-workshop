import { createAccountApi } from "@fpl/account-client";
import type { TransferOptions } from "@fpl/transfer";
import type { components, paths } from "@generated/api";
import { api, createUploadTransfer, unwrap } from "@platform/api/client";

export const { getMe } = createAccountApi<
  paths,
  components["schemas"],
  TransferOptions["onProgress"]
>({
  api,
  unwrap,
  createUploadTransfer,
});
