import type { ReactNode } from "react";
import { CustomSelect } from "@fpl/controls";
import {
  useAccountId,
  useAccountPermission,
} from "@platform/auth/AccountAccess";
import { apiErrorMessage } from "@platform/api/errors";
import { useScriptAnalysis, type AnalysisProps } from "./useScriptAnalysis";
type Props = AnalysisProps & {
  purpose: "previs" | "cards";
  children?: ReactNode;
};

export function ScriptAnalysisControls(props: Props) {
  const owner = useAccountId();
  const allowed = useAccountPermission("models.use");
  const { purpose } = props;
  const receiptKey = JSON.stringify([
    "visual-script-v1",
    owner,
    props.project,
    purpose,
    props.scene,
  ]);
  if (!owner || !allowed)
    return (
      <>
        {props.children}
        <small className="script-analysis-notice">
          当前账号没有模型使用权限。
          {purpose === "previs" ? "规则解析只在本机处理原文，不提取道具。" : ""}
        </small>
      </>
    );
  return (
    <AnalysisControls
      key={receiptKey}
      {...props}
      owner={owner}
      receiptKey={receiptKey}
    />
  );
}

function AnalysisControls(
  props: Props & { owner: string; receiptKey: string },
) {
  const { purpose, children, disabled, source } = props;
  const {
    models,
    available,
    selected,
    setChoice,
    pending,
    waiting,
    error,
    clearReceipt,
    start,
    stop,
  } = useScriptAnalysis(props);
  return (
    <>
      <CustomSelect
        escapeClipping={false}
        ariaLabel="文本模型"
        value={selected?.value ?? ""}
        onChange={setChoice}
        disabled={
          disabled || !!pending || models.isFetching || !available.length
        }
        options={available}
        placeholder={
          models.isError
            ? "目录读取失败"
            : models.isPending
              ? "读取文本模型…"
              : available.length
                ? "选择文本模型"
                : "暂无可用文本模型"
        }
      />
      {waiting ? (
        <button type="button" className="creative-quiet" onClick={stop}>
          停止等待
        </button>
      ) : (
        <button
          type="button"
          className="creative-primary"
          disabled={
            disabled ||
            !source.trim() ||
            (!pending && (!selected || models.isFetching))
          }
          onClick={() => void start()}
        >
          {pending ? "核对上次分析" : purpose === "previs" ? "AI 解析" : "提取"}
        </button>
      )}
      {children}
      <div className="script-analysis-notice">
        {models.isError && (
          <p role="alert">
            无法读取文本模型目录：{apiErrorMessage(models.error)}{" "}
            <button
              type="button"
              className="creative-quiet"
              disabled={disabled || models.isFetching}
              onClick={() => void models.refetch()}
            >
              重新读取
            </button>
          </p>
        )}
        {error && <p role="alert">{error}</p>}
        {pending && !waiting && (
          <p role="status">
            保留了上次分析请求（{pending}
            ）。停止等待不会撤销已提交的任务。请先核对，重新分析可能再次计费。
            <button
              type="button"
              className="creative-quiet"
              disabled={disabled}
              onClick={clearReceipt}
            >
              已核对，清除记录
            </button>
          </p>
        )}
        {purpose === "previs" ? (
          <small>规则解析只在本机处理原文，按冒号识别对白，不提取道具。</small>
        ) : null}
      </div>
    </>
  );
}
