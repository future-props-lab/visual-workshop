import type { ReactNode } from "react";

export type ReferenceMediaKind = "image" | "video" | "audio";

/** Keep each media queue and add entry together inside the shared scroll strip. */
export function ReferenceMediaGroup({ kind, children, addControl }: {
  kind: ReferenceMediaKind;
  children: ReactNode;
  addControl: ReactNode;
}) {
  const label = { image: "图片", video: "视频", audio: "音频" }[kind];
  return (
    <div className="reference-media-group" role="group" aria-label={`${label}队列`} data-reference-kind={kind}>
      <div className="reference-media-queue">{children}</div>
      {addControl}
    </div>
  );
}
