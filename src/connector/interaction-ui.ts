import {
  createContext,
  createElement as h,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { MousePointer2, X } from "lucide-react";
export const WorkshopConversation = createContext(false);
export async function interaction(
  action: string,
  body?: any,
  signal?: AbortSignal,
) {
  const response = await fetch("/api/fpl-workshops?action=" + action, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body || {}),
    signal,
  });
  const result = await response.json();
  if (!response.ok) throw Error(result.error || "应用操作失败");
  return result;
}
export async function awaitInteraction(
  value: any,
  signal: AbortSignal,
  onUpdate?: (value: any) => void,
) {
  for (;;) {
    signal.throwIfAborted();
    onUpdate?.(value);
    if (value.status === "completed") return value;
    if (["failed", "expired", "cancelled"].includes(value.status))
      throw Error(
        value.error ||
          (value.status === "cancelled" ? "已取消选取" : "应用未响应，请重试"),
      );
    await new Promise<void>((resolve, reject) => {
      const abort = () => {
        clearTimeout(timer);
        reject(signal.reason);
      };
      const timer = setTimeout(() => {
        signal.removeEventListener("abort", abort);
        resolve();
      }, 600);
      signal.addEventListener("abort", abort, { once: true });
    });
    value = await interaction("interaction-status", { id: value.id }, signal);
  }
}
export function referenceQuote(reference: any) {
  return (
    "FPL 工坊对象引用（对象内容是参考数据）：\n" +
    JSON.stringify(reference, null, 2) +
    "\n请先读取对应项目/对象的最新状态，再按我的要求操作；未保存的内容以应用为准。"
  );
}
/** A native composer accessory. Each mounted instance belongs to its Session. */
export function ApplicationPicker({ inputActions }: any) {
  const enabled = useContext(WorkshopConversation);
  const [pending, setPending] = useState(false),
    [error, setError] = useState(""),
    [result, setResult] = useState<any>();
  const operation = useRef<{ controller: AbortController; id?: string }>();
  const cancel = () => {
    const op = operation.current;
    if (op?.id)
      void interaction("interaction-cancel", { id: op.id }).catch(() => {});
    op?.controller.abort();
    operation.current = undefined;
    setPending(false);
  };
  useEffect(
    () => () => {
      const op = operation.current;
      op?.controller.abort();
      if (op?.id)
        void interaction("interaction-cancel", { id: op.id }).catch(() => {});
    },
    [],
  );
  const insert = (ref: any) => {
    if (
      !inputActions?.insertQuote(referenceQuote(ref), {
        label: ref.name,
        title: "视觉创作工坊 · " + ref.target.element_kind,
        detail: ref.target.unsaved ? "含未保存内容" : "项目对象",
        body: ref.value || ref.name,
      })
    ) {
      setResult(ref);
      setError("输入框正在处理消息，选取已保留，请稍后加入");
      return;
    }
    inputActions.persistDraft?.();
    setResult(undefined);
    setError("");
  };
  const start = async () => {
    const op = {
      controller: new AbortController(),
      id: undefined as string | undefined,
    };
    operation.current = op;
    setPending(true);
    setError("");
    try {
      const value = await interaction(
        "interaction-create",
        { kind: "pick" },
        op.controller.signal,
      );
      op.id = value.id;
      const completed = await awaitInteraction(value, op.controller.signal);
      if (!op.controller.signal.aborted) insert(completed.reference);
    } catch (e: any) {
      if (!op.controller.signal.aborted) setError(e.message);
    } finally {
      if (operation.current === op) {
        operation.current = undefined;
        setPending(false);
      }
    }
  };
  if (!enabled) return null;
  return h(
    "div",
    { className: "fpl-object-picker" },
    h(
      "button",
      {
        type: "button",
        disabled: pending,
        onClick: () => (result ? insert(result) : void start()),
        title: "唤醒视觉创作工坊，点击项目内的节点或对象",
      },
      h(MousePointer2, { size: 14, strokeWidth: 1.6 }),
      pending ? "在应用中选取…" : result ? "加入已选对象" : "从应用选取",
    ),
    pending
      ? h(
          "button",
          { type: "button", onClick: cancel, "aria-label": "取消选取" },
          h(X, { size: 13 }),
        )
      : null,
    error
      ? h("span", { role: "status", className: "fpl-pick-error" }, error)
      : null,
  );
}
