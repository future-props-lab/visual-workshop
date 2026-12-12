package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

type CreativeWriter interface {
	PutLibraryCard(context.Context, string, string, string, project.CardImageUpdate, func(context.Context) error) (json.RawMessage, error)
	CreateCard(context.Context, string, string, string, project.CardData, func(context.Context) error) (json.RawMessage, error)
	PutCardImages(context.Context, string, string, string, project.CardImageUpdate, func(context.Context) error) (json.RawMessage, error)
	ArchiveCards(context.Context, string, project.CardArchiveInput, func(context.Context) error) (json.RawMessage, error)
	PutStoryboard(context.Context, string, string, project.StoryboardInput, func(context.Context) error) (json.RawMessage, error)
}
type CreativeWrites struct{ Writer CreativeWriter }

func (a CreativeWrites) Install(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/visual-workshop/asset-cards/archive", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		raw, err := jsonio.Decode[json.RawMessage](w, r, 128<<10)
		if err != nil {
			return err
		}
		in, err := project.DecodeCardArchive(raw)
		if err != nil {
			return err
		}
		out, err := a.Writer.ArchiveCards(r.Context(), p.OwnerID, in, p.Refresh)
		if err != nil {
			return err
		}
		if err = p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	for _, base := range []string{"/v1/visual-workshop/asset-cards", "/v1/visual-workshop/projects/{project}/asset-cards"} {
		mux.HandleFunc("POST "+base, endpoint(a.writeCard))
		mux.HandleFunc("PUT "+base+"/{card}", endpoint(a.writeCard))
	}
	mux.HandleFunc("PUT /v1/visual-workshop/projects/{project}/storyboard", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		p, err := creativePrincipal(r)
		if err != nil {
			return err
		}
		raw, err := jsonio.Decode[json.RawMessage](w, r, 4<<20)
		if err != nil {
			return err
		}
		input, err := project.DecodeStoryboard(raw)
		if err != nil {
			return err
		}
		out, err := a.Writer.PutStoryboard(r.Context(), p.OwnerID, r.PathValue("project"), input, p.Refresh)
		if err != nil {
			return err
		}
		if err = p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
func creativePrincipal(r *http.Request) (apphost.Principal, error) {
	p, err := apphost.Current(r.Context())
	if err != nil {
		return p, err
	}
	if !slices.Contains(p.Actor.Scopes, "studio:write") || !slices.Contains(p.Actor.Scopes, "studio:private_read") {
		return p, fault.New(403, "forbidden", "当前授权不能编辑设定卡或分镜")
	}
	return p, nil
}

func (a CreativeWrites) writeCard(w http.ResponseWriter, r *http.Request) error {
	p, err := creativePrincipal(r)
	if err != nil {
		return err
	}
	projectID := r.PathValue("project")
	if projectID == "" && !slices.Contains(protocol.PermissionKeys(p.Account.Role), "content.write") {
		return fault.New(403, "forbidden", "当前账号不能编辑设定卡")
	}
	raw, err := jsonio.Decode[json.RawMessage](w, r, 128<<10)
	if err != nil {
		return err
	}
	request := r.Header.Get("X-FPL-Operation-ID")
	if request == "" {
		request = uuid.NewString()
	}
	var out json.RawMessage
	status := http.StatusOK
	switch {
	case r.Method == http.MethodPost:
		decode := project.DecodeCardData
		if projectID == "" {
			decode = project.DecodeLibraryCard
		}
		input, e := decode(raw)
		if e != nil {
			return e
		}
		status = http.StatusCreated
		w.Header().Set("X-FPL-Operation-ID", request)
		out, err = a.Writer.CreateCard(r.Context(), p.OwnerID, projectID, request, input, p.Refresh)
	case projectID != "":
		input, e := project.DecodeCardImageUpdate(raw)
		if e != nil {
			return e
		}
		out, err = a.Writer.PutCardImages(r.Context(), p.OwnerID, projectID, r.PathValue("card"), input, p.Refresh)
	default:
		input, e := project.DecodeLibraryCardUpdate(raw)
		if e != nil {
			return e
		}
		w.Header().Set("X-FPL-Operation-ID", request)
		out, err = a.Writer.PutLibraryCard(r.Context(), p.OwnerID, r.PathValue("card"), request, input, p.Refresh)
	}
	if err != nil {
		return err
	}
	if err = p.Refresh(r.Context()); err != nil {
		return err
	}
	jsonio.Write(w, status, out)
	return nil
}
