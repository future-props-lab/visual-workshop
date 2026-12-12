import { createProjectLibrary } from "@fpl/project-library";
import { fetchApiBlob } from "@platform/api/client";
import { useAccountId } from "@platform/auth/AccountAccess";
import { relativeTime } from "@shared/lib/date";

export const { ProjectCoverPreview, ProjectLibraryCard } = createProjectLibrary({
  useAccountId,
  readBlob: fetchApiBlob,
  relativeTime,
});
