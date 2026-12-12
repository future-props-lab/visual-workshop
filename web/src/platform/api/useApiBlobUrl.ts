import { createBlobHooks } from "@fpl/transfer/react";
import { fetchApiBlob } from "@platform/api/client";

export const { useApiBlobUrl, useVisibleApiBlobUrl } = createBlobHooks({
  readBlob: fetchApiBlob,
  subscribeReady(notify) {
    window.addEventListener("fpl:media-source-ready", notify);
    return () => window.removeEventListener("fpl:media-source-ready", notify);
  },
});
