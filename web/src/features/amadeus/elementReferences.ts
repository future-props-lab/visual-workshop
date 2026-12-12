import type {
  AssistantElement,
  AssistantElementSource,
} from "@platform/assistantElements";
import type { Reference } from "@fpl/core-ui/assistant-model";

export function elementReference(
  source: AssistantElementSource,
  element: AssistantElement,
): Reference {
  return {
    id: element.id,
    application: source.application,
    name: element.name.slice(0, 200),
    value: (element.value || "").slice(0, 2000),
    source: location.pathname,
    target: {
      project_resource: source.resource,
      project_id: source.projectId,
      element_kind: element.kind,
      element_id: element.id,
      parent_id: element.parentId,
      unsaved: element.unsaved ?? !!source.unsaved,
    },
  };
}

export {
  referenceLimit,
  referenceKey,
  mergeReferences,
} from "@fpl/core-ui/assistant-model";
