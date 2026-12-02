import { createPortal } from "react-dom";
import type { ManagedFile } from "@features/files";
import { ProjectMediaSourceDialog } from "../generation/ProjectMediaSourceDialog";
import type { MaterialUploadDestination, VisualMaterialCategory } from "../api";

export function MaterialUpload({
  projectId,
  categories,
  destination,
  disabled,
  onChange,
  onUpload,
  onAddFiles,
  onClose,
}: {
  projectId: string;
  categories: VisualMaterialCategory[];
  destination: MaterialUploadDestination;
  disabled: boolean;
  onChange: (destination: MaterialUploadDestination) => void;
  onUpload: (files: File[], destination: MaterialUploadDestination) => Promise<unknown>;
  onClose: () => void;
  onAddFiles: (
    files: ManagedFile[],
    destination: MaterialUploadDestination,
  ) => Promise<void>;
}) {
  return createPortal(
    <ProjectMediaSourceDialog
      mode="board"
      projectId={projectId}
      multiple
      limit={50}
      upload={{ categories, destination, disabled, onChange, onUpload }}
      onClose={onClose}
      onConfirm={async (_ids, files) => {
        await onAddFiles(files, destination);
        onClose();
      }}
    />,
    document.body,
  );
}
