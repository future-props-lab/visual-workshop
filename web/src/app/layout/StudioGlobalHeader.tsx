import "./studio-global-header.css";
import { useState } from "react";
import { AccountActionMenu } from "@features/accounts/AccountMenu";
import {
  BookOpen,
  Sparkles,
  UserRound,
  ChevronDown,
  LogOut,
} from "lucide-react";
import { ThemeToggle } from "@shared/ui/ThemeToggle";
import { useOptionalStudioSession } from "@app/StudioSession";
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
  const session = useOptionalStudioSession();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  return (
    <div className="studio-header-actions">
      <a
        className="studio-header-chip"
        href="http://127.0.0.1:9310/model-service"
        target="_blank"
        rel="noreferrer"
      >
        <Sparkles size={16} aria-hidden />
        <span>AI 能力</span>
      </a>
      <a
        className="studio-docs-link"
        href="https://github.com/dsh-plugin-fpl/dsh-visual-workshop#readme"
        target="_blank"
        rel="noreferrer"
      >
        <BookOpen size={18} />
        <span>使用说明</span>
      </a>
      {session ? (
        <AccountActionMenu
          label="本机所有者菜单"
          trigger={
            <>
              <UserRound size={18} />
              <span>本机所有者</span>
              <ChevronDown size={14} />
            </>
          }
          items={[
            {
              label: "退出当前应用",
              icon: <LogOut size={16} />,
              danger: true,
              disabled: busy,
              action: () => {
                setBusy(true);
                setError("");
                void session
                  .logout()
                  .catch(() => setError("退出失败，请重试。"))
                  .finally(() => setBusy(false));
              },
            },
          ]}
        />
      ) : null}
      {error ? <span role="alert">{error}</span> : null}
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
