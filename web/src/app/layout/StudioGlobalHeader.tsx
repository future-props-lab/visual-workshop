import "./studio-global-header.css";
import {
  BookOpen,
  Sparkles,
} from "lucide-react";
import { ThemeToggle } from "@shared/ui/ThemeToggle";
import { openAmadeus } from "@platform/assistant";

export function StudioGlobalHeader({
  assistant = openAmadeus,
}: {
  assistant?: (() => void) | null;
}) {
  return (
    <header className="studio-panel studio-global-header">
      <div className="studio-header-start">
        <div className="studio-header-theme">
          <span>外观</span>
          <ThemeToggle />
        </div>
      </div>
      <StudioHeaderActions assistant={assistant} />
    </header>
  );
}

function StudioHeaderActions({
  assistant: _assistant,
}: {
  assistant: (() => void) | null;
}) {
  return (
    <div className="studio-header-actions">
      <a className="studio-header-chip" href="/core/files" target="_blank" rel="noreferrer">文件库</a>
      <a
        className="studio-header-chip"
        href="/v1/app/core?target=models"
        target="_blank"
        rel="noreferrer"
      >
        <Sparkles size={16} aria-hidden />
        <span>AI 能力</span>
      </a>
      <a
        className="studio-docs-link"
        href="https://github.com/future-props-lab/visual-workshop#readme"
        target="_blank"
        rel="noreferrer"
      >
        <BookOpen size={18} />
        <span>使用说明</span>
      </a>

    </div>
  );
}

export function WorkshopUtilities({
  application,
  projectId,
}: {
  application: string;
  projectId?: string;
}) {
  const open = () =>
    void openAmadeus(projectId ? { application, projectId } : { application });
  return (
    <div className="studio-workshop-utilities">
      <div className="studio-header-theme">
        <ThemeToggle compact />
      </div>
      <StudioHeaderActions assistant={open} />
    </div>
  );
}
