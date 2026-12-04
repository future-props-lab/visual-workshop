import { installPanel } from "./panel-ui.js";
import { createElement as h, useEffect, useRef, useState } from "react";
import { ApprovalCard, approvalDefinition } from "./approval-ui.js";
export { registerApprovalFieldEditor } from "./approval-ui.js";
export const inject = ["uiConversation", "slots"];
export const visualDefinition = {
  kind: "fpl-visual-work",
  target: "chat",
  match(event: any) {
    return event.type === "tool/result" && event.data.meta?.visual_workshop
      ? { id: event.data.message.toolCallId, role: "start" }
      : null;
  },
  start(_context: any, match: any) {
    return match.event.data.meta.visual_workshop;
  },
  update(context: any) {
    return context.state;
  },
  buildViewNode(context: any) {
    if (!context.start) return null;
    return {
      key: context.key,
      kind: "fpl-visual-work",
      id: context.id,
      target: "chat",
      anchorSeq: context.start.event.seq,
      location: context.start.location,
      visibility: "visible",
      groupTree: "turn",
      data: context.state,
    };
  },
};

function Video({ item, sessionId, resolveImage }: any) {
  const [url, setUrl] = useState(""),
    [poster, setPoster] = useState(""),
    [error, setError] = useState("");
  const request = useRef<AbortController | null>(null);
  const load = async () => {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    try {
      setError("");
      setUrl("");
      const query = new URLSearchParams({
        action: "ticket",
        session: sessionId,
        project: item.project_id,
        node: item.node_id,
        output: item.output_id,
      });
      const response = await fetch("/api/fpl-visual-media?" + query, {
        signal: controller.signal,
      });
      if (!response.ok) throw new Error("视频暂不可用，请确认工坊已启动");
      const value = await response.json();
      if (!controller.signal.aborted) setUrl(value.url);
    } catch (e: any) {
      if (!controller.signal.aborted) setError(e.message);
    }
  };
  useEffect(() => {
    void load();
    return () => request.current?.abort();
  }, [sessionId, item.project_id, item.node_id, item.output_id]);
  useEffect(() => {
    let live = true;
    setPoster("");
    const fallback =
      "/api/fpl-visual-media?" +
      new URLSearchParams({
        action: "preview",
        session: sessionId,
        project: item.project_id,
        node: item.node_id,
        output: item.output_id,
      });
    Promise.resolve()
      .then(() =>
        item.attachment ? resolveImage(sessionId, item.attachment) : fallback,
      )
      .then((value) => {
        if (live) setPoster(value || fallback);
      })
      .catch(() => {
        if (live) setPoster(fallback);
      });
    return () => {
      live = false;
    };
  }, [
    sessionId,
    item.project_id,
    item.node_id,
    item.output_id,
    item.attachment,
    resolveImage,
  ]);
  return h(
    "div",
    { className: "fpl-media-video" },
    h(
      "div",
      {
        className: "fpl-media-stage",
        style: {
          position: "relative",
          width: "100%",
          maxWidth: 560,
          aspectRatio: "16 / 9",
          maxHeight: "min(320px, 45vh)",
          overflow: "hidden",
          borderRadius: 10,
          background: "#0b0c0e",
        },
      },
      h("video", {
        "aria-label": item.title || "视频预览",
        src: url || undefined,
        poster: poster || undefined,
        controls: true,
        playsInline: true,
        preload: "metadata",
        style: {
          position: "absolute",
          inset: 0,
          display: "block",
          width: "100%",
          height: "100%",
          maxWidth: "100%",
          maxHeight: "100%",
          objectFit: "contain",
          margin: 0,
        },
        onError: () => setError("播放失败或地址已过期，请重新载入。"),
      }),
    ),
    error
      ? h(
          "div",
          { role: "alert", style: { marginTop: 8 } },
          h("span", {}, error),
          " ",
          h("button", { type: "button", onClick: load }, "重新载入视频"),
        )
      : null,
  );
}
export function WorkCard({
  node,
  sessionId,
  resolveImage,
  renderFactorySlot,
}: any) {
  const value = node.data;
  const [extra, setExtra] = useState(0);
  return h(
    "section",
    {
      "aria-label": value.title,
      className: "fpl-media-card",
      style: {
        boxSizing: "border-box",
        width: "100%",
        maxWidth: 640,
        margin: "16px 0",
        padding: 16,
        border: "1px solid #8885",
        borderRadius: 12,
      },
    },
    h(
      "h3",
      { style: { margin: "0 0 12px", fontSize: 16, fontWeight: 600 } },
      value.title,
    ),
    ...[...(value.items || []), ...(value.more || []).slice(0, extra)].map(
      (item: any, index: number) =>
        h(
          "figure",
          { key: item.output_id, style: { margin: "12px 0 0", minWidth: 0 } },
          item.kind === "video"
            ? h(Video, { item, sessionId, resolveImage })
            : item.attachment || item.kind === "image"
              ? h(
                  "div",
                  { style: { maxWidth: 560 } },
                  renderFactorySlot("conversation.images.content", {
                    images: [
                      item.attachment
                        ? {
                            attachment: item.attachment,
                            label: item.title || "图片预览",
                          }
                        : {
                            preview: {
                              url:
                                "/api/fpl-visual-media?" +
                                new URLSearchParams({
                                  action: "preview",
                                  session: sessionId,
                                  project: item.project_id,
                                  node: item.node_id,
                                  output: item.output_id,
                                }),
                              name: item.output_id,
                            },
                          },
                    ],
                    loadImage: (attachment: any) =>
                      resolveImage(sessionId, attachment),
                    align: "start",
                    compact: true,
                  }),
                )
              : null,
          item.error ? h("p", {}, item.error) : null,
          h(
            "figcaption",
            {
              style: {
                display: "flex",
                flexWrap: "wrap",
                gap: 8,
                alignItems: "center",
                marginTop: 8,
                fontSize: 12,
              },
            },
            h(
              "span",
              {},
              item.title || `候选 ${index + 1}`,
              item.kind === "video"
                ? " · 视频"
                : item.kind === "image"
                  ? " · 图片"
                  : "",
            ),
            h(
              "a",
              { href: item.open_url, target: "_blank", rel: "noreferrer" },
              "在工坊打开",
            ),
            h(
              "details",
              {},
              h(
                "summary",
                { style: { cursor: "pointer", opacity: 0.65 } },
                "素材信息",
              ),
              h(
                "code",
                { style: { overflowWrap: "anywhere" } },
                item.output_id,
              ),
            ),
          ),
        ),
    ),
    value.remaining > extra
      ? h(
          "button",
          { onClick: () => setExtra(Math.min(extra + 4, value.remaining)) },
          `查看更多候选（剩余 ${value.remaining - extra} 个）`,
        )
      : null,
  );
}
export function apply(ctx: any) {
  installPanel(ctx);
  ctx.effect(() => ctx.uiConversation.events.register(approvalDefinition));
  ctx.slots.inject("conversation.chat.node", () =>
    ctx.slots.register(
      { name: "conversation.chat.node", key: "fpl-visual-approval" },
      ApprovalCard,
    ),
  );
  ctx.effect(() => ctx.uiConversation.events.register(visualDefinition));
  const resolveImage = (sessionId: any, attachment: any) =>
    ctx.uiConversation.imageUrl(sessionId, attachment);
  ctx.slots.inject("conversation.chat.node", () =>
    ctx.slots.register(
      {
        name: "conversation.chat.node",
        key: "fpl-visual-work",
        inject: () => ({ resolveImage }),
      },
      WorkCard,
    ),
  );
}
