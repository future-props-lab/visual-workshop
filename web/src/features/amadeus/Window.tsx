import { useMemo, useState } from "react";
import { AssistantWindow } from "@fpl/core-ui/assistant-ui";
import {
  useRuntimeAccess,
  type AccountSessionContext,
} from "@features/accounts";
import { fetchApiBlob, fetchApiJson } from "@platform/api/client";
import { imageVariants } from "@fpl/responsive-image/workshop-variants";
import { AmadeusAvatar } from "./Avatar";
import { ProjectPicker } from "./ProjectPicker";
import { useAppearance } from "./useAppearance";
import { useAmadeusController } from "./useAmadeusController";
import "./window.css";
import "./window-theme.css";
import "./context-panel.css";
import "./side-rail.css";
import "./activity-feed.css";
import "./conversation-layout.css";
import "./capability-dialog.css";
import "./transcript.css";
import "./message-controls.css";
import "./composer.css";
type WindowProps = {
  session: AccountSessionContext;
  standalone?: boolean;
  splitLayout?: { active: boolean; toggle: () => void };
};
export function AmadeusWindow(props: WindowProps) {
  // Remount the controller as well as the view when the authenticated account changes.
  return <AccountWindow key={props.session.me.user.id} {...props} />;
}
function AccountWindow({
  session,
  standalone = false,
  splitLayout,
}: WindowProps) {
  const [initialConversation] = useState(() =>
    standalone
      ? new URLSearchParams(location.search).get("conversation") || undefined
      : undefined,
  );
  const controller = useAmadeusController(
    session.me.user.id,
    initialConversation,
    standalone,
  );
  const media = useMemo(
    () => ({ readBlob: fetchApiBlob }),
    [session.me.user.id],
  );
  const appearance = useAppearance(session);
  const localBrowser = useRuntimeAccess();
  return (
    <AssistantWindow
      owner={session.me.user.id}
      writable={session.me.permission_keys?.includes("content.write") ?? false}
      localBrowser={localBrowser}
      appearance={appearance}
      controller={controller}
      media={media}
      Avatar={AmadeusAvatar}
      ProjectPicker={ProjectPicker}
      workshopImage={(brand) => imageVariants[brand]?.["64"]}
      openFolder={(id) =>
        fetchApiJson(
          `/v1/amadeus/conversations/${encodeURIComponent(id)}/files/open-folder`,
          { method: "POST" },
        )
      }
      standalone={standalone}
      splitLayout={splitLayout}
    />
  );
}
