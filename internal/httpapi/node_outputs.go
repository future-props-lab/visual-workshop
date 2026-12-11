package httpapi

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/future-props-lab/visual-workshop/internal/storage"
	"net/http"
)

type NodeOutputRecords interface {
	AppendOutput(context.Context, string, string, string, storage.NodeOutputCreateInput) (project.Canvas, error)
	SetFinalOutput(context.Context, string, string, string, storage.NodeFinalOutputInput) (project.Canvas, error)
	DeleteOutput(context.Context, string, string, string, string, int64) (project.Canvas, error)
	BindOutput(context.Context, string, string, string, string, storage.NodeOutputBindingInput) (project.Canvas, error)
	InputCandidates(context.Context, string, string, string, string) (json.RawMessage, error)
}

type NodeOutputs struct{ Records NodeOutputRecords }

func (a NodeOutputs) Install(mux *http.ServeMux) {
	const base = "/v1/visual-workshop/projects/{project}/nodes/{node}"
	mux.HandleFunc("POST "+base+"/outputs", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[storage.NodeOutputCreateInput](w, r, 64<<10)
		if err != nil {
			return err
		}
		out, err := a.Records.AppendOutput(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("node"), input)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("PUT "+base+"/final-output", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[storage.NodeFinalOutputInput](w, r, 4<<10)
		if err != nil {
			return err
		}
		out, err := a.Records.SetFinalOutput(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("node"), input)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("DELETE "+base+"/outputs/{output}", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		expected, err := strconv.ParseInt(r.URL.Query().Get("expected_revision"), 10, 64)
		if err != nil || expected < 0 {
			return fault.New(422, "validation_error", "需要画布修订号")
		}
		out, err := a.Records.DeleteOutput(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("node"), r.PathValue("output"), expected)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("PUT "+base+"/outputs/{output}/input-binding", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		input, err := jsonio.Decode[storage.NodeOutputBindingInput](w, r, 4<<10)
		if err != nil {
			return err
		}
		out, err := a.Records.BindOutput(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("node"), r.PathValue("output"), input)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("GET "+base+"/outputs/{output}/input-candidates", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		out, err := a.Records.InputCandidates(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("node"), r.PathValue("output"))
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
