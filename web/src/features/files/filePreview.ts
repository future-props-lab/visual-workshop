import type { ManagedFile, FilePreview } from "./api";

export function previewIdentity(file: ManagedFile, account: string) {
  return JSON.stringify([
    account,
    file.project_id,
    file.id,
    file.reference_id,
    file.revision,
  ]);
}

export function pdfPageCount(metadata: FilePreview | undefined) {
  const pages = metadata?.page_count;
  return metadata?.kind === "pdf" &&
    pages &&
    Number.isSafeInteger(pages) &&
    pages > 0
    ? pages
    : 0;
}

export function filePreviewKind(file: ManagedFile) {
  if (["image", "video", "audio"].includes(file.media_kind))
    return file.media_kind;
  if (file.media_kind !== "document") return "unsupported";
  if (
    file.mime_type === "application/pdf" ||
    /\.pdf$/i.test(file.original_filename)
  )
    return "pdf";
  if (/\.(txt|md|json|csv)$/i.test(file.original_filename ?? "")) return "text";
  return "unsupported";
}

export function previewTime(seconds: number) {
  const total = Math.max(0, Math.floor(Number.isFinite(seconds) ? seconds : 0));
  return `${Math.floor(total / 60)}:${String(total % 60).padStart(2, "0")}`;
}
