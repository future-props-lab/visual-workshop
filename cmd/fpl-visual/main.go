package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assetapi"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediarender"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectcertification"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/workshop"
	"github.com/future-props-lab/fpl-core/packages/go/embedded"
	"github.com/future-props-lab/visual-workshop/internal/coregeneration"
	"github.com/future-props-lab/visual-workshop/internal/generationresult"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
	"github.com/future-props-lab/visual-workshop/internal/httpapi"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/future-props-lab/visual-workshop/internal/schema"
	"github.com/future-props-lab/visual-workshop/internal/storage"
)

func definition() apphost.Definition {
	return apphost.Definition{ApplicationID: "dsh-visual-workshop", DisplayName: "视觉创作工坊", HomePath: "/apps/visual-workshop", Embedded: embedded.Provider{}, Version: "0.6.0-dev", Port: 9361, Editors: true, Upgrade: schema.Upgrade, Initialize: schema.Initialize, Open: openWorkshop}
}

func openWorkshop(ctx context.Context, runtime apphost.Runtime) (http.Handler, func() error, error) {
	previewRenderer, err := mediarender.RequireEnvironment(os.Getenv)
	if err != nil {
		return nil, nil, err
	}
	return workshop.Open(ctx, runtime, "visual", schema.Open, func(w *workshop.Services) (http.Handler, error) {
		db, filesDB, renderDB := w.Business, w.Assets, w.Rendering
		runtime.Editors.OnLastEditorClosed(func(ctx context.Context, owner string) error { return operations.ClearSessionOwner(ctx, db, owner) })
		policy := project.ReferencePolicy{}
		bindings := storage.NewSourceOriginalBindings(filesDB)
		files, err := workshop.OpenLibrary(ctx, runtime, bindings, assets.PolicyDeclaration{Service: "visual", Policy: policy})
		if err != nil {
			return nil, err
		}
		refs, err := retention.NewWithPolicy(db, files, "visual_canvas_reference_mutations", "visual", policy)
		if err != nil {
			return nil, err
		}
		if err := refs.RecoverBeforeServing(ctx); err != nil {
			return nil, err
		}
		store := storage.NewProjects(db, refs)
		store.CardFiles = files
		deletions := &storage.ProjectDeletion{Projects: store, Files: files}
		if err := deletions.Recover(ctx); err != nil {
			return nil, err
		}
		intakes, err := storage.NewGenerationIntakes(ctx, store)
		if err != nil {
			return nil, err
		}
		uploadJournal, err := storage.NewGenerationUploadJournal(ctx, db)
		if err != nil {
			return nil, err
		}
		resultFiles, err := storage.NewGenerationResultFiles(ctx, filesDB)
		if err != nil {
			return nil, err
		}
		originals := storage.NewGenerationOriginals(store, files)
		uploads := &coregeneration.Uploads{Core: runtime.Core, Authority: runtime.Core, Jobs: runtime.Jobs, Originals: originals, Journal: uploadJournal}
		intake := &generationrun.Intake{Store: intakes, Catalog: runtime.Core, Originals: originals, Uploads: uploads, Jobs: runtime.Jobs}
		materializer := generationresult.Materializer{Repository: resultFiles, Originals: generationresult.AssetOriginals{Store: files}, Core: runtime.Core, StagingRoot: runtime.Root}
		results := &storage.GenerationResults{Intakes: intakes, Jobs: runtime.Jobs, Files: materializer}

		jobs, err := generationrun.NewManager(w.WorkerContext(), generationrun.ManagerDependencies{Store: intakes, Core: runtime.Core, Jobs: runtime.Jobs, Originals: originals, Results: results})
		if err != nil {
			return nil, err
		}
		w.AddWorkers(refs.Run, files.RunCleanup)
		w.OnClose(jobs.Close)
		runtime.Editors.Configure(httpapi.EditorFlush, (storage.StopChecks{Business: db, Files: filesDB, Rendering: renderDB, References: refs}).Blockers)

		connections, err := apphost.NewApplicationConnections(runtime.Root, "dsh-visual-workshop", runtime.Origin, runtime.Jobs, httpapi.CanonicalSegmentConnection)
		if err != nil {
			return nil, err
		}
		mux := http.NewServeMux()
		(httpapi.SegmentHandoffs{Connections: connections, Editors: runtime.Editors, Records: &storage.SegmentHandoffs{Projects: store, Files: files}, Root: runtime.Root}).Install(mux)

		(httpapi.Projects{Service: project.Service{Repository: store}}).Install(mux)
		(projectcertification.Handler{Kind: "visual", Apply: store.CertifyProject}).Install(mux)
		(httpapi.ProjectDeletion{Repository: deletions}).Install(mux)
		(httpapi.FileBrowser{Store: store}).Install(mux)
		(httpapi.Canvas{Writer: store}).Install(mux)
		(httpapi.Reads{Records: store}).Install(mux)
		(httpapi.CreativeDetails{Records: store}).Install(mux)
		(httpapi.CreativeWrites{Writer: store}).Install(mux)
		cardCleanups := &storage.CardCleanups{Projects: store, Files: files, References: refs}
		(httpapi.CardCleanups{Records: cardCleanups}).Install(mux)
		(httpapi.CardDeletions{Records: &storage.CardDeletions{Projects: store, Files: files, Cleanup: cardCleanups}}).Install(mux)
		(httpapi.MaterialIdentity{Records: store}).Install(mux)
		(httpapi.GenerationOptions{Catalog: runtime.Core}).Install(mux)
		(httpapi.GenerationWrites{Intake: intake, Scheduler: jobs, Requests: intakes}).Install(mux)
		(httpapi.GenerationControls{Canceller: &storage.GenerationCancels{Intakes: intakes, Jobs: runtime.Jobs, Core: runtime.Core}}).Install(mux)
		(httpapi.GenerationRecovery{Runner: jobs, Records: store}).Install(mux)
		projectFiles := &storage.ProjectFiles{DB: filesDB, Projects: store, Originals: files, StagingRoot: runtime.Root}
		(assetapi.Library{Store: files, Projects: projectFiles, IdentityScope: assets.VisualProject}).Install(mux)
		(httpapi.ProjectCopies{Records: &storage.ProjectCopies{Projects: store, Files: projectFiles}}).Install(mux)
		(httpapi.ScriptWrites{Records: storage.ScriptWriter{Projects: store}}).Install(mux)
		(httpapi.ProjectSettings{Records: storage.ProjectSettings{Projects: store}}).Install(mux)
		(httpapi.PrevisScenes{Records: storage.PrevisScenes{Projects: store, Assets: files}}).Install(mux)
		(httpapi.ReferenceImages{Records: storage.ReferenceImages{Projects: store, Originals: files}}).Install(mux)
		(httpapi.ProjectFolder{Folders: storage.ProjectFolders{Projects: store, Root: runtime.Root}}).Install(mux)
		(httpapi.ProjectAssets{Records: &storage.ProjectAssetLinks{DB: filesDB, Projects: store, Files: projectFiles}}).Install(mux)
		(httpapi.NodeOutputs{Records: &storage.NodeOutputWrites{Projects: store}}).Install(mux)
		(httpapi.ProjectSnapshots{Operations: storage.ProjectSnapshots{Projects: store, Files: projectFiles, Temporary: runtime.Root}, Temporary: runtime.Root}).Install(mux)
		(httpapi.CanvasOperations{Records: store}).Install(mux)
		(httpapi.MaterialUsage{Records: storage.MaterialUsage{Projects: store}}).Install(mux)
		(httpapi.CardRegroup{Records: store}).Install(mux)
		(httpapi.CardGenerations{Records: storage.CardGenerations{Projects: store, Intake: intake, Scheduler: jobs}}).Install(mux)
		(httpapi.Compositions{}).Install(mux)
		(httpapi.NodeUploads{Service: &storage.NodeUploads{Files: projectFiles, Projects: store}}).Install(mux)
		(assetapi.Content{Store: files, Renderer: previewRenderer}).Install(mux)
		if err := httpapi.InstallAssistantOperations(mux, runtime.Peers); err != nil {
			return nil, err
		}
		return mux, nil
	})
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := apphost.Run(ctx, os.Args[1:], definition()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
