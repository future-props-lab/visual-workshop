import { createFrameExportDialog } from "@fpl/frame-export/dialog";
import { LoadingScene } from "@shared/ui/LoadingScene";
import { ResponsiveImage } from "@shared/ui/ResponsiveImage";

export const FrameExportDialog = createFrameExportDialog({
  LoadingScene,
  ResponsiveImage,
});
