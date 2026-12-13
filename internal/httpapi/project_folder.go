package httpapi

import (
	"context"
	"net/http"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projecthttp"
)

type ProjectFolderSource interface {
	VisualProjectFolder(context.Context, string, string) (string, error)
}

type ProjectFolder struct{ Folders ProjectFolderSource }

func (a ProjectFolder) Install(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/visual-workshop/projects/{project}/open-folder", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		return projecthttp.OpenLocalFolder(w, r, actor, a.Folders.VisualProjectFolder)
	}))
}
