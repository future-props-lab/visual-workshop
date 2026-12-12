import { startWorkshop } from "@fpl/loading/boot";
import { brandAsset, localBrandEnabled } from "@platform/programAsset";

void startWorkshop({
  icon: localBrandEnabled ? brandAsset : undefined,
  loadCore: () => import("./entries/core"),
  loadWorkshop: () => import("./entries/visual"),
});
