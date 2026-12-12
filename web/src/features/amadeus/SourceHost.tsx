import { createSourceHost } from "@fpl/assistant-runtime/source-host";
import { useAmadeusBridge } from "./PageContext";
import { elementReference } from "@fpl/assistant-runtime/elements";
import { workshopProjects } from "@fpl/core-ui/assistant-model";

export const AmadeusSourceHost = createSourceHost({
  useBridge: useAmadeusBridge,
  elementReference,
  workshopProjects,
});
