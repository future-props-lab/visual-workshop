import type { ProjectCreation } from "@fpl/project-library/management";
import {
  createVisualWorkshopProject,
  getVisualWorkshopProject,
  type VisualWorkshopProject,
} from "../api";

export const visualProjectCreation: ProjectCreation<VisualWorkshopProject> = {
  prepare: (_, operationId) => () =>
    createVisualWorkshopProject("未命名项目", "canvas", operationId),
  reload: (id) => getVisualWorkshopProject(id),
};
