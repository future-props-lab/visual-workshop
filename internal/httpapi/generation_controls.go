package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sourcevalue"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
)

type GenerationCanceller interface {
	Cancel(context.Context, generationrun.Subject, string, json.Number) (json.RawMessage, error)
}
type GenerationControls struct{ Canceller GenerationCanceller }

// Install registers cancellation only. Result materialization recovery has its
// own controller and cannot borrow this queue-only authorization.
func (a GenerationControls) Install(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/visual-workshop/generation-tasks/{task}/cancel", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		raw, err := jsonio.Decode[map[string]any](w, r, 64<<10)
		if err != nil {
			return err
		}
		expected, valid := sourcevalue.Integer(raw["expected_revision"])
		if !valid || strings.HasPrefix(expected.String(), "-") {
			return fault.New(422, "validation_error", "取消请求需要非负expected_revision")
		}
		if a.Canceller == nil {
			return fault.New(503, "visual_generation_unavailable", "生成取消入口尚未连接")
		}
		proof, err := actor.CaptureBackgroundJob(r.Context())
		if err != nil {
			return err
		}
		out, err := a.Canceller.Cancel(r.Context(), generationrun.Subject{Owner: actor.OwnerID, Token: actor.Token, Actor: proof}, r.PathValue("task"), expected)
		if err != nil {
			if refreshErr := actor.Refresh(r.Context()); refreshErr != nil {
				return refreshErr
			}
			return err
		}
		if err = actor.Refresh(r.Context()); err != nil {
			return err
		}
		if len(out) == 0 || !json.Valid(out) {
			return fault.New(503, "visual_generation_unavailable", "取消回执暂不可读")
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
