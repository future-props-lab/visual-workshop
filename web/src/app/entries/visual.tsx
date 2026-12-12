import { LoadingState } from "@shared/ui/LoadingState";
import { lazy, Suspense } from "react";
import { createRoot } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StudioAuthGate } from "@app/StudioAuthGate";
import { PageErrorBoundary } from "@fpl/controls/page-recovery";
import { recoverPage } from "@fpl/navigation";
import { ViewportBounds, DialogLoadingContext } from "@fpl/controls";
import "@fpl/controls/viewport-bounds.css";
import "./generation-select.css";
import "@fpl/theme/base.css";
import "@app/tailwind.css";
import "@fpl/theme/studio.css";
import "@fpl/theme/independent.css";

const VisualApplication = lazy(() => import("./VisualApplication"));
const queryClient = new QueryClient({
  defaultOptions: { queries: { staleTime: 10000, retry: 1 } },
});

createRoot(document.getElementById("root")!).render(
  <DialogLoadingContext value={LoadingState}>
    <PageErrorBoundary onRecover={recoverPage}>
      <ViewportBounds />
      <QueryClientProvider client={queryClient}>
        <StudioAuthGate>
          <Suspense
            fallback={
              <LoadingState label="正在打开视觉创作工坊…" variant="page" />
            }
          >
            <VisualApplication />
          </Suspense>
        </StudioAuthGate>
      </QueryClientProvider>
    </PageErrorBoundary>
  </DialogLoadingContext>,
);
