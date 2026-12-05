package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/future-props-lab/fpl-core/apphost"
	"github.com/future-props-lab/fpl-core/apphost/assetapi"
	"github.com/future-props-lab/fpl-core/apphost/assets"
	"github.com/future-props-lab/fpl-core/apphost/retention"
	"github.com/future-props-lab/visual-workshop/internal/httpapi"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/future-props-lab/visual-workshop/internal/schema"
	"github.com/future-props-lab/visual-workshop/internal/storage"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
)

func definition() apphost.Definition {
	return apphost.Definition{ApplicationID: "dsh-visual-workshop", Version: "0.6.0-dev", Port: 9361, Editors: true, Upgrade: schema.Upgrade, Initialize: schema.Initialize, Open: func(ctx context.Context, runtime apphost.Runtime) (http.Handler, func() error, error) {
		db, err := schema.Open(ctx, runtime.Root, "visual")
		if err != nil {
			return nil, nil, err
		}
		filesDB, err := schema.Open(ctx, runtime.Root, "assets")
		if err != nil {
			db.Close()
			return nil, nil, err
		}
		renderDB, err := schema.Open(ctx, runtime.Root, "rendering")
		if err != nil {
			filesDB.Close()
			db.Close()
			return nil, nil, err
		}
		cleanup := func() error { return errors.Join(renderDB.Close(), filesDB.Close(), db.Close()) }
		policy := project.ReferencePolicy{}
		files, err := assets.New(ctx, filesDB, filepath.Join(runtime.Root, "assets"), assets.PolicyDeclaration{Service: "visual", Policy: policy})
		if err != nil {
			cleanup()
			return nil, nil, err
		}
		refs, err := retention.NewWithPolicy(db, files, "visual_canvas_reference_mutations", "visual", policy)
		if err != nil {
			cleanup()
			return nil, nil, err
		}
		if err := refs.RecoverExclusive(ctx); err != nil {
			cleanup()
			return nil, nil, err
		}
		if err := refs.ResumePending(ctx); err != nil {
			cleanup()
			return nil, nil, err
		}
		store := storage.NewProjects(db, refs)
		workers, cancel := context.WithCancel(context.Background())
		var group sync.WaitGroup
		group.Go(func() { refs.Run(workers) })
		group.Go(func() { files.RunCleanup(workers) })
		closeApp := func() error { cancel(); group.Wait(); return cleanup() }
		runtime.Editors.Configure(httpapi.EditorFlush, (storage.StopChecks{Business: db, Files: filesDB, Rendering: renderDB, References: refs}).Blockers)
		mux := http.NewServeMux()
		(httpapi.Projects{Service: project.Service{Repository: store}}).Install(mux)
		(httpapi.FileBrowser{Store: store}).Install(mux)
		(httpapi.Canvas{Writer: store}).Install(mux)
		(httpapi.Reads{Records: store}).Install(mux)
		(httpapi.GenerationOptions{Catalog: runtime.Core}).Install(mux)
		(assetapi.Library{Store: files}).Install(mux)
		(assetapi.Content{Store: files}).Install(mux)
		if err := httpapi.InstallAssistantOperations(mux, runtime.Peers); err != nil {
			return nil, nil, errors.Join(err, closeApp())
		}
		return mux, closeApp, nil
	}}
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := apphost.Run(ctx, os.Args[1:], definition()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
