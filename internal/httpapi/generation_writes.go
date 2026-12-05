package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"

	"github.com/future-props-lab/fpl-core/apphost"
	"github.com/future-props-lab/fpl-kit/fault"
	"github.com/future-props-lab/fpl-kit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
	"github.com/future-props-lab/visual-workshop/internal/generationrun"
)

type GenerationCreator interface {
	Create(context.Context, generationrun.Subject, string, string, json.RawMessage, *generation.Batch) (generation.Admission, error)
}
type GenerationScheduler interface {
	Ready(context.Context) error
	Enqueue(generationrun.Subject, generation.Admission) (int, error)
}
type GenerationRequests interface {
	Get(context.Context, string, string) (generation.StoredIntake, error)
	Observe(context.Context, string, string) (generation.Admission, error)
}
type GenerationWrites struct {
	Intake    GenerationCreator
	Scheduler GenerationScheduler
	Requests  GenerationRequests
	// Composite is enabled only after the actual merger/publication is wired.
	// A missing merger must fail before preparing or paying for child tasks.
	Composite bool
}

var generationRequestID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func (a GenerationWrites) Install(mux *http.ServeMux) {
	const base = "/v1/visual-workshop"
	for _, batch := range []bool{false, true} {
		path := "/generation-tasks"
		if batch {
			path = "/generation-batches"
		}
		mux.HandleFunc("POST "+base+"/projects/{project}"+path, endpoint(func(w http.ResponseWriter, r *http.Request) error {
			actor, err := apphost.Current(r.Context())
			if err != nil {
				return err
			}
			if a.Intake == nil || a.Scheduler == nil {
				return fault.New(503, "generation_intake_unavailable", "生成任务入口尚未连接")
			}
			if err := a.Scheduler.Ready(r.Context()); err != nil {
				return err
			}
			id := r.Header.Get("X-FPL-Operation-ID")
			if !generationRequestID.MatchString(id) {
				return fault.New(422, "generation_request_id_required", "生成请求需要固定的X-FPL-Operation-ID；结果未知时只核对原请求")
			}
			w.Header().Set("X-FPL-Operation-ID", id)
			raw, err := jsonio.Decode[json.RawMessage](w, r, 2<<20)
			if err != nil {
				return err
			}
			var spec *generation.Batch
			if batch {
				task, count, output, err := generationinput.NormalizeBatch(raw)
				if err != nil {
					return err
				}
				if output == "composite" && !a.Composite {
					return fault.New(503, "generation_composite_unavailable", "宫格合图发布尚未连接；没有提交模型任务")
				}
				raw = task
				spec = &generation.Batch{GridSize: count, GridOutput: output}
			}
			proof, err := actor.CaptureBackgroundJob(r.Context())
			if err != nil {
				return err
			}
			subject := generationrun.Subject{Owner: actor.OwnerID, Token: actor.Token, Actor: proof}
			admission, err := a.Intake.Create(r.Context(), subject, id, r.PathValue("project"), raw, spec)
			if err != nil {
				return err
			}
			// The private manager owns the service context. A disconnected HTTP
			// response cannot cancel a successfully admitted paid task.
			if _, err := a.Scheduler.Enqueue(subject, admission); err != nil {
				return err
			}
			if err := actor.Refresh(r.Context()); err != nil {
				return err
			}
			if len(admission.Result) == 0 || !json.Valid(admission.Result) {
				return fault.New(503, "generation_response_unconfirmed", "原任务已保留，请按固定请求编号核对")
			}
			jsonio.Write(w, 200, admission.Result)
			return nil
		}))
	}
	mux.HandleFunc("GET "+base+"/generation-requests/{request}", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		id := r.PathValue("request")
		if !generationRequestID.MatchString(id) {
			return fault.New(422, "validation_error", "生成请求编号无效")
		}
		if a.Requests == nil {
			return fault.New(503, "generation_intake_unavailable", "生成请求核对入口尚未连接")
		}
		stored, err := a.Requests.Get(r.Context(), actor.OwnerID, id)
		if err != nil {
			return err
		}
		kind := "task"
		if stored.Batch != nil {
			kind = "batch"
		}
		out := map[string]any{"request_id": id, "state": stored.State, "result_kind": kind}
		if stored.State == "active" {
			admission, err := a.Requests.Observe(r.Context(), actor.OwnerID, id)
			if err != nil {
				return err
			}
			out["result"] = admission.Result
		}
		if err := actor.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
