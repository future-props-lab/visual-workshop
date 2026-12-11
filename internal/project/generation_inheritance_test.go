package project

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
)

type generationPinFacts struct {
	selectedFacts
	calls int
}

func (f *generationPinFacts) InheritedFrom(_ context.Context, kind, resource, id string) (bool, error) {
	f.calls++
	return kind == "generation-input" && resource == "plan" && id == "input", nil
}

func TestCanvasGenerationInheritanceIsRetentionOnlyAndExplicit(t *testing.T) {
	p := ReferencePolicy{}
	ctx := context.Background()
	metadata, carried := []string{}, []string{"input"}
	c := assets.ReferenceChange{RequestID: "request", Kind: "canvas", ResourceID: "project", ScopeID: "plan", Expected: 0, Assets: []string{"input"}, MetadataAssets: &metadata, CarriedAssets: &carried}
	canonical, err := p.Canonical(c)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(canonical)
	restored, err := p.Parse(raw)
	if err != nil || restored.ScopeID != "plan" || restored.ResourceID != "project" || restored.Kind != "canvas" {
		t.Fatal("changed target set identity", err)
	}
	for _, mode := range []string{"carry", "metadata", "new-not-carried", "other-plan", "not-in-plan", "missing-fact-port"} {
		t.Run(mode, func(t *testing.T) {
			input := c
			facts := &generationPinFacts{}
			var port assets.ReferenceFacts = facts
			asset := assets.Asset{ID: "input"}
			switch mode {
			case "metadata":
				input.MetadataAssets = &[]string{"input"}
			case "new-not-carried":
				input.CarriedAssets = &[]string{}
			case "other-plan":
				input.ScopeID = "other-plan"
			case "not-in-plan":
				asset.ID = "outside"
			case "missing-fact-port":
				port = &selectedFacts{}
			}
			err := p.ValidateSelectedAsset(ctx, port, input, asset)
			if (err == nil) != (mode == "carry") {
				t.Fatal("unexpected scope", mode, err)
			}
			if (mode == "metadata" || mode == "new-not-carried") && facts.calls != 0 {
				t.Fatal("new read consulted history")
			}
		})
	}
	ordinary := c
	ordinary.ScopeID = ""
	if err := p.ValidateSelectedAsset(ctx, &generationPinFacts{}, ordinary, assets.Asset{ID: "input"}); err == nil {
		t.Fatal("ordinary canvas inferred predecessor")
	}
}
