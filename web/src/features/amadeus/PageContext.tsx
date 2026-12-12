import { createAssistantPageContext } from "@fpl/assistant-runtime/page";
import { elementReference } from "./elementReferences";

export const { AmadeusPageContext, useAmadeusBridge, createPageBridge } =
  createAssistantPageContext(elementReference);
