import { createWorkshopProjectPicker } from "@fpl/assistant-runtime/project-picker";
import { fetchApiJson } from "@platform/api/client";

export const ProjectPicker = createWorkshopProjectPicker(fetchApiJson);
