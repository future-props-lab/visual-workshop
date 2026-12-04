package httpapi

import (
	"github.com/future-props-lab/fpl-core/apphost"
	"net/http"
)

// InstallAssistantOperations publishes only reads implemented by this provider.
// Public IDs preserve the original automation contract; data stays in this app.
func InstallAssistantOperations(mux *http.ServeMux, peers ...*apphost.PeerRoutes) error {
	return apphost.InstallAssistantOperations(mux, []apphost.ReadOperation{
		{ID: "visual.list_projects", Resource: "visual", Path: "/v1/visual-workshop/projects", Summary: "列出本账号视觉项目"},
		{ID: "visual.get_project", Project: true, Resource: "visual", Path: "/v1/visual-workshop/projects/{project_id}", Summary: "读取本账号视觉项目"},
		{ID: "visual.get_canvas", Resource: "visual", Path: "/v1/visual-workshop/projects/{project_id}/canvas", Summary: "读取本账号画布"},
	}, peers...)
}
