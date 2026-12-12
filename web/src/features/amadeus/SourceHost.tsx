import { createSourceHost } from "@fpl/assistant-runtime/source-host";
import { refreshAmadeusProject } from "@platform/assistant";
import { useAmadeusBridge } from "./PageContext";
import { elementReference } from "./elementReferences";
import { workshopProjects } from "./projectScope";

export const AmadeusSourceHost = createSourceHost({
  useBridge: useAmadeusBridge,
  elementReference,
  workshopProjects,
  refreshProject: refreshAmadeusProject,
});
