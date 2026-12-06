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
  brandAsset: import.meta.env.VITE_FPL_LOCAL_BRAND === "1"
    ? "/brand/visual-workshop-mark.png"
    : "/app-icon.svg",
  assetPrefix: "/core-assets",
  localBrand: import.meta.env.VITE_FPL_LOCAL_BRAND === "1",
  product: {
    application: "dsh-visual-workshop",
    fileBrowser,
    name: "视觉创作工坊",
    projectsUrl: "/apps/visual-workshop",
  },
});
createRoot(document.getElementById("root")!).render(<CoreWorkspace home={VisualWorkshopHome} />);
