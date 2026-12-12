import type { Context } from "@fpl/core-ui/assistant-model";

import {workshopProjects} from "./projectCatalog";
export {workshopProjects} from "./projectCatalog";

type Workshop = (typeof workshopProjects)[number];
export type ProjectReference = {
  resource: Workshop["resource"];
  id: string;
  title: string;
};
export const projectKey = (project: ProjectReference) =>
  `${project.resource}:${project.id}`;
export const maxSelectedProjects = 20;

export function projectFromContext(
  context: Context,
): ProjectReference | undefined {
  const workshop = workshopProjects.find((item) =>
    context.projectResource
      ? item.resource === context.projectResource
      : context.path?.split("/")[2] === item.app,
  );
  if (workshop && typeof context.projectId === "string" && context.projectId)
    return {
      resource: workshop.resource,
      id: context.projectId,
      title:
        typeof context.title === "string" && context.title.trim()
          ? context.title
          : context.projectId,
    };
}

function projectContext(project: ProjectReference, owner: string): Context {
  const workshop = workshopProjects.find(
    (item) => item.resource === project.resource,
  )!;
  return {
    windowId: 0,
    projectId: project.id,
    projectResource: project.resource,
    title: project.title,
    application: workshop.title,
    focused: false,
    userId: owner,
    accountId: owner,
  };
}

export function selectedProjectContexts(
  page: Context[],
  projects: ProjectReference[],
  owner: string,
) {
  const contextByProject = new Map<string, Context>();
  const otherContexts = page.filter((context) => {
    const project = projectFromContext(context);
    if (!project) return true;
    contextByProject.set(projectKey(project), context);
    return false;
  });
  return [
    ...otherContexts,
    ...projects.map((project) => ({
      ...projectContext(project, owner),
      ...contextByProject.get(projectKey(project)),
      projectResource: project.resource,
    })),
  ];
}
