import type { components } from "@generated/api";

export type ProjectFile = components["schemas"]["VisualAssetOut"];
type Target =
  { asset_id: string } | { project_id: string; reference_id: string };

// The project may contain both original files and links. A partial link must
// never turn into a write to the original, even when it has a valid asset ID.
export function projectFileTarget(
  file: ProjectFile,
  projectId: string,
): Target | undefined {
  if (
    !projectId ||
    file.project_id !== projectId ||
    typeof file.id !== "string" ||
    !file.id.trim() ||
    !Number.isSafeInteger(file.revision) ||
    file.revision < 0
  )
    return;
  if (
    file.source === "project" &&
    file.is_reference === false &&
    file.reference_id == null
  )
    return { asset_id: file.id };
  if (
    file.source === "library" &&
    file.is_reference === true &&
    typeof file.reference_id === "string" &&
    file.reference_id.trim()
  )
    return { project_id: projectId, reference_id: file.reference_id };
}
