import { WorkshopUtilities } from "@app/layout/StudioGlobalHeader";
import { lazy, Suspense, useMemo } from "react";
import { GenerationIdentityContext } from "@features/visual-workshop/generation/generationIdentity";
import { useStudioSession } from "@app/StudioSession";
import { WorkshopShell } from "@app/layout/WorkshopShell";
import { RuntimeAccessProvider } from "@features/accounts";
import {
  AmadeusPageProvider,
  AmadeusWorkspace,
} from "@features/amadeus/PageProvider";
import { VISUAL_WORKSHOP_MODULE as visual } from "@features/visual-workshop/module";
import { useAccountPermission } from "@platform/auth/AccountAccess";
import { NavigationProtection } from "@fpl/navigation";
import { LoadingState } from "@shared/ui/LoadingState";
import { useWorkshopNavigation } from "@app/routing/useWorkshopNavigation";
import { ApplicationUpdate } from "./ApplicationUpdate";

const Canvas = lazy(visual.pages.canvas);
const Projects = lazy(visual.pages.projects);
const Assets = lazy(visual.pages.assets);
const AssetProjects = lazy(visual.pages.assetProjects);
const CardLibrary = lazy(visual.pages.cardLibrary);
const Tasks = lazy(visual.pages.tasks);
const ReadOnlyVisual = lazy(() =>
  import("@features/visual-workshop/ReadOnlyVisual").then((module) => ({
    default: module.ReadOnlyVisual,
  })),
);

function VisualWorkspace() {
  const writable = useAccountPermission("content.write");
  const { route, navigate } = useWorkshopNavigation(visual);
  const openCanvas = (id: string) => navigate("visual-workshop-canvas", id);
  const openAssets = (id: string) => navigate("visual-workshop-assets", id);
  const openProjects = () => navigate("visual-workshop-projects");
  const page = route?.page ?? "visual-workshop-projects";
  const projectId = route?.projectId;
  const utilities = <WorkshopUtilities />;

  if (writable && page === "visual-workshop-canvas" && projectId) {
    return (
      <Suspense
        fallback={<LoadingState label="正在打开画布…" variant="page" />}
      >
        <Canvas key={projectId} projectId={projectId} onBack={openProjects} />
      </Suspense>
    );
  }

  return (
    <WorkshopShell
      module={visual}
      page={page}
      navigate={(next) =>
        navigate(
          next,
          next === "visual-workshop-assets" ? projectId : undefined,
        )
      }
      onBack={() => window.location.assign("/core/")}
    >
      <Suspense
        fallback={<LoadingState label="正在打开页面…" variant="region" />}
      >
        {page === "visual-workshop-tasks" ? (
          <Tasks
            utilities={utilities}
            onOpenProject={openCanvas}
            onOpenAssets={openAssets}
          />
        ) : page === "visual-workshop-card-library" ? (
          <CardLibrary utilities={utilities} readOnly={!writable} />
        ) : page === "visual-workshop-assets" ? (
          !projectId ? (
            <AssetProjects utilities={utilities} onOpen={openAssets} />
          ) : (
            <Assets
              key={projectId}
              utilities={utilities}
              projectId={projectId}
              onCanvas={() => openCanvas(projectId)}
              onProjects={openProjects}
              readOnly={!writable}
            />
          )
        ) : writable ? (
          <Projects
            utilities={utilities}
            onOpenProject={openCanvas}
            onOpenAssets={openAssets}
          />
        ) : (
          <>
            {projectId && (
              <div className="readonly-page button-row">
                <button className="btn" onClick={() => openAssets(projectId)}>
                  项目素材
                </button>
              </div>
            )}
            <ReadOnlyVisual
              key={projectId}
              utilities={utilities}
              projectId={projectId}
              onOpen={openCanvas}
              onBack={openProjects}
            />
          </>
        )}
      </Suspense>
    </WorkshopShell>
  );
}

export default function VisualApplication() {
  const session = useStudioSession();
  const owner = session.me.user.id;
  const generationIdentity = useMemo(() => ({
    owner,
    service: new URL(String(import.meta.env.VITE_API_BASE || "/"), window.location.href).href,
  }), [owner]);
  const assistantOnly = location.pathname.replace(/\/+$/, "") === "/amadeus";
  return (
    <RuntimeAccessProvider>
      <AmadeusPageProvider
        key={owner}
        session={session}
        workspaceOnly={assistantOnly}
      >
        <NavigationProtection>
          <ApplicationUpdate />
          {assistantOnly ? (
            <AmadeusWorkspace session={session} />
          ) : (
            <GenerationIdentityContext value={generationIdentity}>
              <VisualWorkspace />
            </GenerationIdentityContext>
          )}
        </NavigationProtection>
      </AmadeusPageProvider>
    </RuntimeAccessProvider>
  );
}
