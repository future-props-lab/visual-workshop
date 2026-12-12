package httpapi

import (
	"context"
	"net/http"
	"os"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/snapshothttp"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/future-props-lab/visual-workshop/internal/storage"
)

type SnapshotOperations interface {
	Export(context.Context, string, string, func(context.Context) error) (*os.File, string, error)
	Import(context.Context, string, *os.File, func(context.Context) error) (project.Project, []storage.SnapshotWarning, error)
}

type ProjectSnapshots struct {
	Operations SnapshotOperations
	Temporary  string
}

func (a ProjectSnapshots) Install(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/visual-workshop/projects/{project}/snapshot", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		file, name, err := a.Operations.Export(r.Context(), actor.OwnerID, r.PathValue("project"), actor.Refresh)
		if err != nil {
			return err
		}
		defer projectarchive.Discard(file)
		if err := actor.Refresh(r.Context()); err != nil {
			return err
		}
		snapshothttp.Serve(w, r, file, name)
		return nil
	}))
	mux.HandleFunc("POST /v1/visual-workshop/projects/snapshot-imports", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		upload, err := snapshothttp.Stage(w, r, a.Temporary)
		if err != nil {
			return err
		}
		defer projectarchive.Discard(upload)
		value, warnings, err := a.Operations.Import(r.Context(), actor.OwnerID, upload, actor.Refresh)
		if err != nil {
			return err
		}
		if err := actor.Refresh(r.Context()); err != nil {
			return err
		}
		if warnings == nil {
			warnings = []storage.SnapshotWarning{}
		}
		jsonio.Write(w, 200, map[string]any{"project": value, "warnings": warnings})
		return nil
	}))
}
