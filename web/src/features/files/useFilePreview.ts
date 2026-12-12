import { useState } from "react";
import { ApiError } from "@platform/api/errors";
import { useApiBlobUrl } from "@platform/api/useApiBlobUrl";
import { filePreviewKind, pdfPageCount } from "./filePreview";
import { useQuery } from "@tanstack/react-query";
import { getFilePreview, type ManagedFile } from "./api";
import { fileQueryKeys } from "./queryKeys";

export function useFilePreviewMetadata(
  file: ManagedFile,
  account: string,
  enabled: boolean,
) {
  return useQuery({
    queryKey: [...fileQueryKeys.preview(file.id, file.revision), account],
    queryFn: ({ signal }) => getFilePreview(file.id, signal),
    enabled,
    staleTime: 60_000,
    gcTime: 0,
    retry: false,
  });
}

export function useFilePreview(file: ManagedFile, account: string) {
  const [attempt, setAttempt] = useState(0);
  const kind = filePreviewKind(file);
  const [requestedPage, setPage] = useState(1);
  const [decodeFailed, setDecodeFailed] = useState(false);
  const needsMetadata = kind === "pdf" || kind === "text";
  const metadata = useFilePreviewMetadata(file, account, needsMetadata);
  const pages = pdfPageCount(metadata.data);
  const page = Math.min(requestedPage, pages || 1);
  const unsupported =
    kind === "unsupported" ||
    (kind === "pdf" && !pages) ||
    (kind === "text" && metadata.data?.kind !== "text");
  const id = encodeURIComponent(file.id);
  const path =
    unsupported || (needsMetadata && metadata.error)
      ? null
      : kind === "pdf"
        ? `/v1/files/${id}/thumbnail?size=1280&page=${page}`
        : kind === "image"
          ? `/v1/files/${id}/${file.mime_type === "image/svg+xml" ? "content" : "thumbnail?size=1280"}`
          : ["video", "audio"].includes(kind)
            ? `/v1/files/${id}/content`
            : null;
  const blob = useApiBlobUrl(
    path ? `${path}${path.includes("?") ? "&" : "?"}attempt=${attempt}` : null,
  );
  const readError = blob.error || (needsMetadata ? metadata.error : null);
  const failed = readError || decodeFailed;
  const loading = blob.loading || (needsMetadata && metadata.isPending);

  const denied =
    readError instanceof ApiError && [401, 403].includes(readError.status);
  function retry() {
    if (needsMetadata && metadata.error) {
      void metadata.refetch({ cancelRefetch: false });
      return;
    }
    setDecodeFailed(false);
    setAttempt((value) => value + 1);
  }
  return {
    kind,
    page,
    pages,
    setPage,
    denied,
    failed,
    loading,
    unsupported,
    metadata: metadata.data,
    blob,
    readError,
    retry,
    onDecodeError: () => setDecodeFailed(true),
  };
}
