import { lazy } from "react";
import { createAssistantPageLayout } from "@fpl/assistant-runtime/page-layout";
import { SplitResizeHandle } from "@fpl/core-ui/assistant-ui";
import type { AccountSessionContext } from "@features/accounts";
import { AssistantElements } from "@fpl/assistant-runtime/elements";
import { LoadingState } from "@shared/ui/LoadingState";
import { AmadeusPageContext, createPageBridge } from "./PageContext";
import { AmadeusSourceHost } from "./SourceHost";
import { DshSourceBridge } from "./DshSourceBridge";
import "@fpl/core-ui/assistant-styles/sidebar.css";

export const { AmadeusPageProvider, AmadeusWorkspace } =
  createAssistantPageLayout({
    ownerOf: (session: AccountSessionContext) => session.me.user.id,
    service: import.meta.env.VITE_FPL_SERVICE,
    AmadeusPageContext,
    createPageBridge,
    AssistantElements,
    SourceHost: () => (
      <>
        <AmadeusSourceHost />
        <DshSourceBridge />
      </>
    ),
    Window: lazy(() =>
      import("./Window").then((module) => ({ default: module.AmadeusWindow })),
    ),
    loading: <LoadingState label="正在打开 Amadeus…" variant="page" />,
    SplitResizeHandle,
  });
