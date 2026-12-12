import type { WorkshopSession } from "@fpl/core-ui/auth";
import type { components } from "@generated/api";

export type AccountSessionContext = WorkshopSession<
  components["schemas"]["AuthMeOut"]
>;

export { ProjectCertification } from "./ProjectCertification";
