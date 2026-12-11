package httpapi

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
)

type GenerationCatalog interface {
	GenerationOptions(context.Context, string) (protocol.GenerationOptions, error)
}

// GenerationOptions projects Core's account-scoped declarations into Visual's
// existing public DTO. Provider routing remains private to Core.
type GenerationOptions struct{ Catalog GenerationCatalog }

func (a GenerationOptions) Install(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/visual-workshop/generation-options", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		if a.Catalog == nil {
			return fault.New(503, "model_catalog_unavailable", "模型目录暂不可读")
		}
		options, err := a.Catalog.GenerationOptions(r.Context(), actor.Token)
		if err != nil {
			return err
		}
		// Keep the source DTO's field set without duplicating provider templates.
		models := make([]map[string]json.RawMessage, 0, len(options.Models))
		for _, row := range options.Models {
			raw, err := json.Marshal(row)
			if err != nil {
				return err
			}
			var public map[string]json.RawMessage
			if err := json.Unmarshal(raw, &public); err != nil {
				return err
			}
			projected := make(map[string]json.RawMessage, len(generationOptionFields))
			for _, field := range generationOptionFields {
				projected[field] = public[field]
			}
			models = append(models, projected)
		}
		if err := actor.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, map[string]any{"models": models})
		return nil
	}))
}

var generationOptionFields = [...]string{"id", "provider_id", "provider_name", "icon", "kind", "slug", "label", "description", "parameter_fields", "sizes", "max_reference_images", "supports_seed", "max_prompt_length", "video_capabilities", "workflow_capabilities", "reference_mime_types"}
