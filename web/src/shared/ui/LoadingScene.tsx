import { createLoadingScene, workshopArtwork } from "@fpl/loading";
import { programAsset, localBrandEnabled } from "@platform/programAsset";

export const LoadingScene = createLoadingScene({
  getArtwork() {
    if (!localBrandEnabled) return;
    return workshopArtwork(programAsset("/brand/loading/"));
  },
});
