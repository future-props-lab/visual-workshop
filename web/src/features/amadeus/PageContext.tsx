import { createAssistantPageContext } from "@fpl/assistant-runtime/page";
import { elementReference } from "@fpl/assistant-runtime/elements";

export const { AmadeusPageContext, useAmadeusBridge, createPageBridge } =
  createAssistantPageContext(elementReference);
