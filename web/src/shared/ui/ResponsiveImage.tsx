import { createResponsiveImage } from "@fpl/responsive-image";
import { imageVariants } from "@fpl/responsive-image/workshop-variants";
import { programAsset } from "@platform/programAsset";

export const ResponsiveImage = createResponsiveImage({
  base: import.meta.env.BASE_URL,
  programAsset,
  variants: imageVariants,
});
