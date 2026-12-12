import { createReadOnlyMedia } from "@fpl/controls/read-only";
import { useAccountId } from "@platform/auth/AccountAccess";
import { useApiBlobUrl } from "@platform/api/useApiBlobUrl";
import { ImagePreview } from "./ImagePreview";
import { LoadingState } from "./LoadingState";

export const { ReadOnlyMedia } = createReadOnlyMedia({
  useAccountId,
  useApiBlobUrl,
  ImagePreview,
  LoadingState,
});
