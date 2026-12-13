import { buildWorkshopWeb } from "../.runtime/core-source/packages/js/runtime/workshop-build/build-web.mjs";
import { resolve } from "node:path";

await buildWorkshopWeb(resolve(import.meta.dirname, ".."), {
  local: process.argv.includes("--local"),
  brand: { mark: "visual-workshop-mark.png", requiredFiles: ["visual-workshop-mark-cutout.png"] },
});
