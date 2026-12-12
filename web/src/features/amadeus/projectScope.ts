import { createProjectSelection } from "@fpl/assistant-runtime/page";
import { workshopProjects } from "./projectCatalog";

export { workshopProjects };

export const {
  useProjectSelection,
  selectedProjectContexts,
  projectKey,
  maxSelectedProjects,
} = createProjectSelection(workshopProjects);
