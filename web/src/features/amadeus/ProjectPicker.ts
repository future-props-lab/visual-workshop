import {
  createProjectPicker,
  type ProjectPage,
} from "@fpl/assistant-runtime/project-picker";
import { fetchApiJson } from "@platform/api/client";
import {
  maxSelectedProjects,
  projectKey,
  workshopProjects,
} from "./projectScope";

export const ProjectPicker = createProjectPicker({
  workshopProjects,
  maxSelectedProjects,
  projectKey,
  toProject: ({ resource }, { id, title }) => ({ resource, id, title }),
  async readPage(workshop, { signal, query }) {
    const { result } = await fetchApiJson<{ result: ProjectPage }>(
      "/v1/amadeus/operations/read",
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          operation: `${workshop.resource}.${workshop.list}`,
          arguments: query ? { query } : {},
        }),
        signal,
      },
    );
    return result;
  },
});
