import { AlertCircle } from "lucide-react";
import type { GenerationTask } from "../api";
import "./generation-activity.css";

export function GenerationFailure({
  task,
  previewVersion,
}: {
  task?: GenerationTask;
  previewVersion?: number;
}) {
  if (task?.status !== "failed") return null;
  return (
    <div className="visual-generation-failure" role="alert">
      <div>
        <AlertCircle size={16} aria-hidden="true" />
        <strong>最近一次生成失败</strong>
        <a href="/apps/visual-workshop/tasks">查看生成任务</a>
      </div>
      <p>{task.error_message || "生成未完成，请查看任务详情。"}</p>
      <p>
        本次未产生新输出。
        {previewVersion !== undefined &&
          `下方仍在预览已有版本 v${previewVersion}。`}
      </p>
    </div>
  );
}
