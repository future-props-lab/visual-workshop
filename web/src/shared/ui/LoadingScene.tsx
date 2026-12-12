import { createLoadingScene } from "@fpl/loading";
import { programAsset, localBrandEnabled } from "@platform/programAsset";

const PROPS = [
  "phonewave",
  "pocket-watch",
  "metal-upa",
  "divergence-meter",
  "flip-phone",
  "gel-banana",
  "dr-pepper",
  "time-machine",
];

export const LoadingScene = createLoadingScene({
  getArtwork() {
    if (!localBrandEnabled) return;
    const root = programAsset("/brand/loading/");
    return {
      dial: `${root}loading-dial.svg`,
      poster: `${root}kurisu-run.png`,
      webpPoster: `${root}kurisu-run.webp`,
      animation: `${root}kurisu-run.webm`,
      props: PROPS.map((name) => ({ name, src: `${root}${name}.webp` })),
    };
  },
});
