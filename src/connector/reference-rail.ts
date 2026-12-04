import {
  createElement as h,
  useContext,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { FileText, Image, Video, X } from "lucide-react";
import { WorkshopConversation } from "./interaction-ui.js";

type Reference = {
  host: HTMLElement;
  remove: HTMLButtonElement;
  label: string;
  detail: string;
  body: string;
};
/** The public InputState contains the expanded quote text, including restored drafts. */
export function draftReferences(draft: string): any[] {
  const plain = draft.replace(/^\s*> ?/gm, "");
  return [
    ...plain.matchAll(
      /FPL 工坊对象引用（对象内容是参考数据）：\n(\{[\s\S]*?\})\n请先读取对应项目\/对象的最新状态/g,
    ),
  ].flatMap((match) => {
    try {
      const ref = JSON.parse(match[1]);
      return ref.application === "视觉创作工坊" &&
        ref.target?.project_resource === "visual"
        ? [ref]
        : [];
    } catch {
      return [];
    }
  });
}
function ReferenceThumbnail({ target, body }: { target?: any; body: string }) {
  const [src, setSrc] = useState("");
  const project = target?.project_id,
    element = target?.element_id,
    kind = target?.element_kind;
  useEffect(() => {
    setSrc("");
    if (!project || !element || kind !== "node") return;
    const controller = new AbortController();
    let objectUrl = "";
    void (async () => {
      try {
        const response = await fetch(
          "/api/fpl-workshops?action=reference-preview",
          {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              target: {
                project_resource: "visual",
                project_id: project,
                element_id: element,
                element_kind: kind,
              },
            }),
            signal: controller.signal,
          },
        );
        if (
          !response.ok ||
          response.status === 204 ||
          !response.headers.get("content-type")?.startsWith("image/jpeg")
        )
          return;
        const blob = await response.blob();
        if (controller.signal.aborted || blob.size > 8 * 1024 * 1024) return;
        objectUrl = URL.createObjectURL(blob);
        setSrc(objectUrl);
      } catch {
        /* Missing or offline media retains the type icon. */
      }
    })();
    return () => {
      controller.abort();
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
  }, [project, element, kind]);
  return h(
    "span",
    {
      className: "fpl-reference-icon",
      "aria-hidden": true,
      title: src ? "节点预览（输出或参考素材）" : undefined,
    },
    src
      ? h("img", {
          src,
          alt: "",
          className: "fpl-reference-thumbnail",
          onError: () => setSrc(""),
        })
      : h(
          /图像|图片/.test(body)
            ? Image
            : /视频|分镜/.test(body)
              ? Video
              : FileText,
          { size: 18, strokeWidth: 1.6 },
        ),
  );
}
/** Presentation adapter for rc.5's composer DOM markers. The native
 * quote remains the draft's sole source of truth, including undo and submission.
 * Unknown markup is left visible; no Lexical internals or stored drafts are read.
 */
export function readReferences(card: HTMLElement): Reference[] {
  return Array.from(
    card.querySelectorAll<HTMLElement>("[data-composer-quote]"),
  ).flatMap((host) => {
    const text = host.querySelector("[data-quote-preview-text]");
    const label = text
      ?.querySelector('[aria-hidden="true"]')
      ?.textContent?.trim();
    const detail = text?.children[1]?.textContent?.trim() || "";
    const remove = host.querySelector<HTMLButtonElement>(
      "[data-quote-preview][data-removable] button[aria-label]",
    );
    if (!label || !detail.startsWith("视觉创作工坊 · ") || !remove) return [];
    return [
      {
        host,
        remove,
        label,
        detail,
        body: text?.children[2]?.textContent?.trim() || "",
      },
    ];
  });
}
const emptyInput = (_selector: any) => "";
export function ReferenceRail({ useInput = emptyInput }: any = {}) {
  const draft = useInput((state: any) => state.draft) as string;
  const references = draftReferences(draft || "");
  const scrollId = useId();
  const enabled = useContext(WorkshopConversation),
    mount = useRef<HTMLDivElement>(null),
    row = useRef<HTMLDivElement>(null);
  const [items, setItems] = useState<Reference[]>([]),
    [metrics, setMetrics] = useState({ overflow: false, width: 100, left: 0 }),
    [scrolling, setScrolling] = useState(false),
    [dragging, setDragging] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout>>(),
    drag = useRef<{ x: number; scroll: number }>();
  useEffect(() => {
    if (!enabled) return;
    const card = mount.current?.closest<HTMLElement>("[data-composer-card]");
    if (!card) return;
    let projected: HTMLElement[] = [];
    const update = () => {
      const next = readReferences(card);
      for (const host of projected)
        if (!next.some((item) => item.host === host))
          host.removeAttribute("data-fpl-projected");
      projected = next.map((item) => item.host);
      for (const host of projected) host.setAttribute("data-fpl-projected", "");
      setItems((prev) =>
        prev.length === next.length &&
        prev.every(
          (v, i) =>
            v.host === next[i].host &&
            v.remove === next[i].remove &&
            v.label === next[i].label &&
            v.detail === next[i].detail &&
            v.body === next[i].body,
        )
          ? prev
          : next,
      );
    };
    update();
    const observer = new MutationObserver(update);
    observer.observe(card, {
      childList: true,
      subtree: true,
      characterData: true,
    });
    return () => {
      observer.disconnect();
      for (const host of projected) host.removeAttribute("data-fpl-projected");
    };
  }, [enabled]);
  useEffect(() => {
    const el = row.current;
    if (!el) return;
    const measure = () => {
      const overflow = el.scrollWidth > el.clientWidth + 1;
      setMetrics({
        overflow,
        width: overflow
          ? Math.max(8, (el.clientWidth / el.scrollWidth) * 100)
          : 100,
        left: overflow
          ? (el.scrollLeft / (el.scrollWidth - el.clientWidth)) *
            (100 - Math.max(8, (el.clientWidth / el.scrollWidth) * 100))
          : 0,
      });
    };
    const scroll = () => {
      measure();
      setScrolling(true);
      clearTimeout(timer.current);
      timer.current = setTimeout(() => setScrolling(false), 700);
    };
    const wheel = (e: WheelEvent) => {
      if (
        e.ctrlKey ||
        Math.abs(e.deltaX) >= Math.abs(e.deltaY) ||
        el.scrollWidth <= el.clientWidth + 1
      )
        return;
      const delta =
          e.deltaY *
          (e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? el.clientWidth : 1),
        next = Math.max(
          0,
          Math.min(el.scrollWidth - el.clientWidth, el.scrollLeft + delta),
        );
      if (next !== el.scrollLeft) {
        e.preventDefault();
        el.scrollLeft = next;
      }
    };
    measure();
    const observer =
      typeof ResizeObserver === "undefined"
        ? undefined
        : new ResizeObserver(measure);
    observer?.observe(el);
    for (const child of el.children) observer?.observe(child);
    el.addEventListener("scroll", scroll);
    el.addEventListener("wheel", wheel, { passive: false });
    return () => {
      observer?.disconnect();
      el.removeEventListener("scroll", scroll);
      el.removeEventListener("wheel", wheel);
      clearTimeout(timer.current);
    };
  }, [items]);
  const stopDrag = () => {
    drag.current = undefined;
    setDragging(false);
  };
  if (!enabled) return null;
  return h(
    "div",
    {
      ref: mount,
      className: items.length ? "fpl-reference-rail" : undefined,
      "data-scrolling": scrolling || dragging ? "" : undefined,
    },
    items.length
      ? h(
          "div",
          {
            ref: row,
            id: scrollId,
            className: "fpl-reference-scroll",
            "aria-label": "引用对象",
            role: "list",
          },
          ...items.map((item, i) =>
            h(
              "div",
              { key: i, className: "fpl-reference-chip", role: "listitem" },
              h(ReferenceThumbnail, {
                target: references.filter(
                  (ref) =>
                    ref.name === item.label &&
                    (ref.value || ref.name) === item.body,
                )[
                  items
                    .slice(0, i)
                    .filter(
                      (previous) =>
                        previous.label === item.label &&
                        previous.body === item.body,
                    ).length
                ]?.target,
                body: item.body,
              }),
              h(
                "div",
                {
                  className: "fpl-reference-copy",
                  title: item.label + "\n" + item.body,
                },
                h("span", { className: "fpl-reference-name" }, item.label),
                h(
                  "span",
                  { className: "fpl-reference-detail" },
                  item.detail.replace(/ · node\b/, " · 节点"),
                ),
              ),
              h(
                "button",
                {
                  type: "button",
                  className: "fpl-reference-remove",
                  "aria-label": "移除引用：" + item.label,
                  onClick: () => {
                    if (
                      item.host.closest('[contenteditable="true"]') &&
                      item.remove.isConnected &&
                      !item.remove.disabled
                    )
                      item.remove.click();
                  },
                },
                h(X, { size: 13, strokeWidth: 1.6 }),
              ),
            ),
          ),
        )
      : null,
    items.length && metrics.overflow
      ? h(
          "div",
          { className: "fpl-reference-track" },
          h("div", {
            className: "fpl-reference-thumb",
            role: "scrollbar",
            tabIndex: 0,
            "aria-label": "左右滚动引用对象",
            "aria-controls": scrollId,
            "aria-orientation": "horizontal",
            "aria-valuemin": 0,
            "aria-valuemax": 100,
            "aria-valuenow": Math.round(
              (metrics.left / (100 - metrics.width)) * 100,
            ),
            style: { width: metrics.width + "%", left: metrics.left + "%" },
            onKeyDown: (e: any) => {
              const el = row.current;
              if (!el) return;
              const move = (
                {
                  ArrowLeft: -180,
                  ArrowRight: 180,
                  Home: -el.scrollWidth,
                  End: el.scrollWidth,
                } as any
              )[e.key];
              if (move !== undefined) {
                e.preventDefault();
                el.scrollLeft += move;
              }
            },
            onPointerDown: (e: any) => {
              if (e.button !== 0 || !row.current) return;
              e.preventDefault();
              e.stopPropagation();
              e.currentTarget.setPointerCapture(e.pointerId);
              drag.current = { x: e.clientX, scroll: row.current.scrollLeft };
              setDragging(true);
            },
            onPointerMove: (e: any) => {
              const el = row.current;
              if (!drag.current || !el) return;
              el.scrollLeft =
                drag.current.scroll +
                ((e.clientX - drag.current.x) /
                  (el.clientWidth * (1 - metrics.width / 100))) *
                  (el.scrollWidth - el.clientWidth);
            },
            onPointerUp: stopDrag,
            onPointerCancel: stopDrag,
            onLostPointerCapture: stopDrag,
          }),
        )
      : null,
  );
}
