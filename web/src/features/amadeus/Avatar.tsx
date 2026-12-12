import { createAssistantAvatar } from "@fpl/assistant-runtime/avatar";
import { unzipSync } from "fflate";
import { Application, Assets, type Texture } from "pixi.js";
import { ResponsiveImage } from "@shared/ui/ResponsiveImage";
import {
  AMADEUS_PACKAGE_URL,
  AMADEUS_POSTER_URL,
  AMADEUS_STAGE_POSTER_URL,
} from "@shared/live2d/bundled";
import { renderStaticPose } from "@shared/live2d/fallback";
import { createPoseMeshes } from "@shared/live2d/mesh";

export const AmadeusAvatar = createAssistantAvatar({
  packageUrl: AMADEUS_PACKAGE_URL,
  poster: AMADEUS_POSTER_URL,
  stagePoster: AMADEUS_STAGE_POSTER_URL,
  Image: ResponsiveImage,
  async readPackage(url, signal) {
    const response = await fetch(url, { credentials: "same-origin", signal });
    if (!response.ok) throw new Error("Amadeus 模型文件无法读取");
    const bytes = await response.arrayBuffer();
    signal.throwIfAborted();
    return unzipSync(new Uint8Array(bytes));
  },
  renderer: {
    createApplication: () => new Application(),
    loadTexture: (src) => Assets.load<Texture>({ src, parser: "texture" }),
    createPoseMeshes,
    renderStaticPose,
  },
});
