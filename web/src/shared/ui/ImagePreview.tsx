import { createImagePreview } from "@fpl/responsive-image";
import { useApiBlobUrl } from "@platform/api/useApiBlobUrl";
import { LoadingState } from "./LoadingState";
import { ResponsiveImage } from "./ResponsiveImage";

export const ImagePreview = createImagePreview({
  ResponsiveImage,
  LoadingState,
  useApiBlobUrl,
  subscribeReady(notify) {
    window.addEventListener("fpl:media-source-ready", notify);
    return () => window.removeEventListener("fpl:media-source-ready", notify);
  },
});
