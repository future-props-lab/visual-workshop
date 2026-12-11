package httpapi

import (
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"net/http"
)

// InstallAssistantOperations publishes declared capabilities implemented by this provider.
// Public IDs preserve the original automation contract; data stays in this app.
func InstallAssistantOperations(mux *http.ServeMux, peers ...*apphost.PeerRoutes) error {
	return apphost.InstallAssistantCapabilities(mux, []apphost.ReadOperation{
		{ID: "visual.list_projects", Resource: "visual", Path: "/v1/visual-workshop/projects", Summary: "列出本账号视觉项目"},
		{ID: "visual.get_project", Project: true, Resource: "visual", Path: "/v1/visual-workshop/projects/{project_id}", Summary: "读取本账号视觉项目"},
		{ID: "visual.get_canvas", Resource: "visual", Path: "/v1/visual-workshop/projects/{project_id}/canvas", Summary: "读取本账号画布"},
	}, visualAssistantWrites(), peers...)
}

func visualAssistantWrites() []apphost.WriteOperation {
	return []apphost.WriteOperation{{ID: "visual.create_project", Resource: "visual", Method: "POST", Path: "/v1/visual-workshop/projects", Summary: "创建本账号项目（需批准）", BodySchema: map[string]any{"type": "object", "properties": map[string]any{"title": map[string]any{"type": "string", "minLength": 1, "maxLength": 120}, "kind": map[string]any{"type": "string", "enum": []string{"image", "video", "canvas"}}}, "required": []string{"title", "kind"}, "additionalProperties": false}}}
}
