import { workshopAssets } from "@fpl/responsive-image/sources";

export const { programAsset, localBrandEnabled, brandAsset, cutoutAsset } = workshopAssets(
  "visual-workshop",
  import.meta.env.BASE_URL,
  import.meta.env.VITE_FPL_LOCAL_BRAND === "1",
);
