package httpapi

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
)

type GenerationRecoverer interface {
	Recover(context.Context, generationrun.Subject, string) error
}
type GenerationTaskReader interface {
	Generation(context.Context, string, string, bool) (json.RawMessage, error)
}
type GenerationRecovery struct {
	Runner  GenerationRecoverer
	Records GenerationTaskReader
}

func (a GenerationRecovery) Install(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/visual-workshop/generation-tasks/{task}/retry-materialization", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		if a.Runner == nil || a.Records == nil {
			return fault.New(503, "generation_result_recovery_unavailable", "原结果恢复服务尚未连接")
		}
		proof, err := actor.CaptureBackgroundJob(r.Context())
		if err != nil {
			return err
		}
		subject := generationrun.Subject{Owner: actor.OwnerID, Token: actor.Token, Actor: proof}
		if err := a.Runner.Recover(r.Context(), subject, r.PathValue("task")); err != nil {
			return err
		}
		out, err := a.Records.Generation(r.Context(), actor.OwnerID, r.PathValue("task"), false)
		if err != nil {
			return err
		}
		if err := actor.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
