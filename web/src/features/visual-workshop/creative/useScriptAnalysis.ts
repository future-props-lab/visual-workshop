import { useState, useLayoutEffect, useRef } from "react";
import { useQuery } from "@tanstack/react-query";
import { apiErrorMessage } from "@platform/api/errors";
import { parseAnalysis, type ScriptAnalysis } from "./scriptAnalysis";
import {
  getTextModels,
  runAnalysisTask,
  verifyScriptAccount,
} from "./scriptTasks";
export type AnalysisProps = {
  project: string;
  scene?: string;
  revision?: number;
  source: string;
  disabled: boolean;
  onBusy: (busy: boolean) => void;
  onBegin: () => void;
  onResult: (result: ScriptAnalysis, signal: AbortSignal) => Promise<void>;
};
export function useScriptAnalysis({
  owner,
  receiptKey,
  project,
  source,
  revision,
  disabled,
  onBusy,
  onBegin,
  onResult,
}: AnalysisProps & { owner: string; receiptKey: string }) {
  const models = useQuery({
    queryKey: ["visual", "script-models", owner],
    queryFn: ({ signal }) => getTextModels(signal),
    retry: false,
  });
  const [choice, setChoice] = useState("");
  const [pending, setPending] = useState(() => {
    try {
      return sessionStorage.getItem(receiptKey);
    } catch {
      return null;
    }
  });
  const [error, setError] = useState("");
  const [waiting, setWaiting] = useState(false);
  const active = useRef<AbortController | null>(null);
  const available =
    models.isSuccess && !models.isPlaceholderData ? models.data : [];
  const selected = available.find((item) => item.value === choice);
  useLayoutEffect(() => {
    if (!selected) setChoice("");
  }, [selected]);
  useLayoutEffect(() => {
    setError("");
    return () => active.current?.abort();
  }, [source, revision]);

  function clearReceipt() {
    try {
      sessionStorage.removeItem(receiptKey);
      setPending(null);
      setError("");
    } catch {
      setError("无法清除本页记录，请检查会话存储权限。");
    }
  }

  async function start() {
    if (
      active.current ||
      disabled ||
      !source.trim() ||
      (!pending && (!selected || models.isFetching))
    )
      return;
    const controller = new AbortController();
    const { signal } = controller;
    active.current = controller;
    function finish() {
      if (active.current !== controller) return;
      active.current = null;
      setWaiting(false);
      onBusy(false);
    }
    signal.addEventListener("abort", finish, { once: true });
    setWaiting(true);
    onBusy(true);
    setError("");
    try {
      if (!pending) {
        const current = await models.refetch({ throwOnError: true });
        signal.throwIfAborted();
        if (!current.data?.some((m) => m.value === choice)) {
          setChoice("");
          throw new Error("所选文本模型已不可用，请重新选择。");
        }
      }
      await verifyScriptAccount(owner, signal);
      signal.throwIfAborted();
      // Only the opaque operation ID survives closing this dialog. Never
      // persist script text locally or repeat a POST to check its outcome.
      const requestId = pending || crypto.randomUUID();
      if (!pending) {
        try {
          sessionStorage.setItem(receiptKey, requestId);
        } catch {
          throw new Error(
            "无法记录分析请求编号，请允许本页使用会话存储后再试。",
          );
        }
        setPending(requestId);
      }
      onBegin();
      const task = await runAnalysisTask(
        { project, revision },
        source,
        requestId,
        signal,
        pending ? undefined : selected,
      );
      signal.throwIfAborted();
      await verifyScriptAccount(owner, signal);
      signal.throwIfAborted();
      if (task.status === "completed") {
        const analysis = parseAnalysis(source, task.text);
        setWaiting(false);
        await onResult(analysis, signal);
        signal.throwIfAborted();
      }
      clearReceipt();
      if (task.status !== "completed")
        throw new Error(
          task.error ||
            (task.status === "cancelled" ? "任务已取消" : "剧本分析失败"),
        );
    } catch (failure) {
      if (!signal.aborted) setError(apiErrorMessage(failure));
    } finally {
      signal.removeEventListener("abort", finish);
      finish();
    }
  }

  return {
    models,
    available,
    selected,
    setChoice,
    pending,
    waiting,
    error,
    clearReceipt,
    start,
    stop: () => active.current?.abort(),
  };
}
