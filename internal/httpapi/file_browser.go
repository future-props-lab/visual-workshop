package httpapi

import (
	"context"
	"github.com/future-props-lab/fpl-core/apphost"
	"github.com/future-props-lab/fpl-core/protocol"
	"net/http"
)

type FileBrowser struct {
	Store interface {
		FileProjects(context.Context, string) ([]protocol.FileProjectSummary, error)
	}
}

func (f FileBrowser) Install(mux *http.ServeMux) {
	(apphost.ProjectFileBrowser{Projects: f.Store.FileProjects}).Install(mux)
}
