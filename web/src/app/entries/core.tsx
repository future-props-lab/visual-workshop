import { brandAsset, localBrandEnabled } from "@platform/programAsset";
import { lazy } from "react";
import { fileBrowser } from "@platform/fileBrowser";
import { createRoot } from "react-dom/client";
import { CoreWorkspace, configureCorePlatform } from "@fpl/core-ui";
import "@fpl/core-ui/style.css";
const VisualWorkshopHome = lazy(() => import("@features/visual-workshop/home/VisualWorkshopHome"));
configureCorePlatform({
  apiPrefix: "/v1/core",
  routePrefix: "/core",
  csrfCookie: "dsh_visual_workshop_csrf",
  brandAsset,
  assetPrefix: "/core-assets",
  localBrand: localBrandEnabled,
  product: {
    application: "dsh-visual-workshop",
    fileBrowser,
    name: "视觉创作工坊",
    projectsUrl: "/apps/visual-workshop",
  },
});
createRoot(document.getElementById("root")!).render(<CoreWorkspace home={VisualWorkshopHome} />);
