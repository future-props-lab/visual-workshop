package httpapi

import (
	"context"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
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
