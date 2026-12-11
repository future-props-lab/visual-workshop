package httpapi

import (
	"context"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
	"net/http"
)

type ProjectCopyRecords interface {
	Copy(context.Context, string, string, string, func(context.Context) error) (project.Project, []project.CopyWarning, error)
}

type ProjectCopies struct{ Records ProjectCopyRecords }

func (a ProjectCopies) Install(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/visual-workshop/projects/{project}/copies", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[struct {
			RequestID string `json:"request_id"`
		}](w, r, 4096)
		if err != nil {
			return err
		}
		if _, err := uuid.Parse(input.RequestID); err != nil {
			return fault.New(422, "validation_error", "复制请求编号无效")
		}
		copied, warnings, err := a.Records.Copy(r.Context(), actor.OwnerID, r.PathValue("project"), input.RequestID, actor.Refresh)
		if err != nil {
			return err
		}
		body := map[string]any{"project": copied, "copy_scope": "design-v1"}
		if len(warnings) > 0 {
			body["warnings"] = warnings
		}
		jsonio.Write(w, 200, body)
		return nil
	}))
}
