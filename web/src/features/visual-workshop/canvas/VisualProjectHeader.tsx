import {ProjectFilesLink} from '@shared/ui/ProjectFilesLink';
import {
  ProjectCreativeTools,
  type CreativeToolActions,
  type CreativeTool,
  type ProjectWorkspace,
} from "../ProjectCreativeTools";
import { ResponsiveImage } from "@shared/ui/ResponsiveImage";
import { AmadeusButton } from "@platform/AmadeusButton";
import { AppWindow, ArrowLeft, Pencil, Sun, Moon } from "lucide-react";
import { useTheme } from "@shared/ui/theme";
import { BoardMenu } from "../board/BoardMenu";
import { WorkbenchViewToggle } from "../WorkbenchViewToggle";
import { useSyncExternalStore } from "react";

const compactHeaderQuery = "(max-width: 700px)";
function subscribeHeaderSize(notify: () => void) {
  const media = window.matchMedia(compactHeaderQuery);
  media.addEventListener("change", notify);
  return () => media.removeEventListener("change", notify);
}
const isCompactHeader = () => window.matchMedia(compactHeaderQuery).matches;

export type VisualProjectHeaderProps = CreativeToolActions & {
  activeView?: "canvas" | "board";
  activeTool?: CreativeTool;
  workspace?: ProjectWorkspace;
  hideCreativeTools?: boolean;
  onCanvas?: () => void;
  busy?: boolean;
  onBoard?: () => void;
  projectTitle: string;
  title: string;
  editingTitle: boolean;
  saveStateText?: string;
  saveState: "saving" | "saved" | "conflict" | "error";
  onBack: () => void;
  onStartTitleEditing: () => void;
  onTitleChange: (title: string) => void;
  onSubmitTitle: () => void;
  onBlurTitle: () => void;
};

export function VisualProjectHeader({
  onWorkbench,
  onCanvas,
  onBoard,
  activeView,
  onPrevis,
  onScript,
  activeTool,
  workspace,
  hideCreativeTools = false,
  projectTitle,
  title,
  editingTitle,
  saveState,
  saveStateText,
  onBack,
  onStartTitleEditing,
  onTitleChange,
  onSubmitTitle,
  onBlurTitle,
  busy,
}: VisualProjectHeaderProps) {
  const [theme, setTheme] = useTheme();
  const compact = useSyncExternalStore(subscribeHeaderSize, isCompactHeader);
  const status =
    saveStateText ??
    {
      saved: "已保存",
      saving: "保存中",
      conflict: "存在冲突",
      error: "保存失败",
    }[saveState];
  return (
    <header className="visual-project-header visual-canvas-topbar">
        <ProjectFilesLink />
      <div className="project-header-identity">
        <button
          type="button"
          aria-label="返回项目列表"
          disabled={busy}
          onClick={onBack}
        >
          <ArrowLeft size={16} aria-hidden />
        </button>
        <ResponsiveImage
          className="project-header-brand"
          src="/brand/visual-workshop-mark-cutout.png"
          alt=""
        />
        {editingTitle ? (
          <form
            onSubmit={(event) => {
              event.preventDefault();
              onSubmitTitle();
            }}
          >
            <input
              aria-label="项目名称"
              autoFocus
              maxLength={120}
              value={title}
              onChange={(event) => onTitleChange(event.target.value)}
              onBlur={onBlurTitle}
            />
          </form>
        ) : (
          <button
            type="button"
            className="project-header-title"
            title={projectTitle}
            disabled={busy}
            onClick={onStartTitleEditing}
          >
            <span>{projectTitle}</span>
            <Pencil size={12} aria-hidden />
          </button>
        )}
        <span
          className={`canvas-save-state project-header-status ${saveState}`}
          role="status"
          title={status}
        >
          <span aria-hidden className="project-save-dot" />
          <span className="project-save-text">{status}</span>
        </span>
      </div>
      {!hideCreativeTools && (
        <ProjectCreativeTools
          active={workspace ?? activeTool ?? "workbench"}
          onWorkbench={onWorkbench ?? onCanvas}
          onScript={onScript}
          onPrevis={onPrevis}
          disabled={busy}
        />
      )}
      {activeView && onCanvas && onBoard && (
        <div className="project-header-view">
          <WorkbenchViewToggle
            view={activeView}
            onView={(next) => (next === "canvas" ? onCanvas() : onBoard())}
            disabled={busy}
          />
        </div>
      )}
      <div className="project-header-actions">
        <AmadeusButton className="project-header-assistant" />
        <button
          type="button"
          aria-label={theme === "dark" ? "切换浅色" : "切换深色"}
          title={theme === "dark" ? "切换浅色" : "切换深色"}
          onClick={() => setTheme(theme === "dark" ? "light" : "dark")}
        >
          {theme === "dark" ? (
            <Sun size={16} aria-hidden />
          ) : (
            <Moon size={16} aria-hidden />
          )}
        </button>
        <BoardMenu
          label="项目更多操作"
          items={[
            ...(compact && activeView && onCanvas && onBoard
              ? [
                  {
                    label: "切换到画布",
                    onSelect: onCanvas,
                    disabled: busy || activeView === "canvas",
                  },
                  {
                    label: "切换到看板",
                    onSelect: onBoard,
                    disabled: busy || activeView === "board",
                  },
                ]
              : []),
            ...(compact
              ? [
                  {
                    label: "重命名项目",
                    onSelect: onStartTitleEditing,
                    disabled: busy,
                  },
                ]
              : []),
            {
              label: "新建窗口",
              icon: <AppWindow size={16} aria-hidden />,
              onSelect: () =>
                window.open(
                  window.location.href,
                  "_blank",
                  "noopener,noreferrer",
                ),
            },
            ...(compact
              ? [
                  { label: "浅色", onSelect: () => setTheme("light") },
                  { label: "深色", onSelect: () => setTheme("dark") },
                ]
              : []),
          ]}
        />
      </div>
    </header>
  );
}
