package project

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
)

func TestIndependentGenerationInputPinsUseProjectScopeWithoutHistoryAuthority(t *testing.T) {
	p := ReferencePolicy{}
	ids, carried := []string{"original"}, []string{}
	c := assets.ReferenceChange{RequestID: "request", Kind: "generation-input", ResourceID: "plan-one", ScopeID: "project", Expected: -1, Assets: ids, MetadataAssets: &ids, CarriedAssets: &carried}
	canonical, err := p.Canonical(c)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(canonical)
	restored, err := p.Parse(raw)
	if err != nil || restored.ScopeID != "project" || restored.ResourceID != "plan-one" {
		t.Fatal(err)
	}
	file := assets.Asset{ID: "original", ProjectID: sql.NullString{String: "project", Valid: true}}
	if err := p.ValidateSelectedAsset(context.Background(), &selectedFacts{}, restored, file); err != nil {
		t.Fatal("independent plan failed current project proof", err)
	}
	file.ProjectID.String = "plan-one"
	if err := p.ValidateSelectedAsset(context.Background(), &selectedFacts{}, restored, file); err == nil {
		t.Fatal("plan identity used as project authority")
	}
	file.ProjectID = sql.NullString{}
	if err := p.ValidateSelectedAsset(context.Background(), &selectedFacts{linked: true}, restored, file); err != nil {
		t.Fatal(err)
	}
	facts := &selectedFacts{inherited: true}
	if err := p.ValidateSelectedAsset(context.Background(), facts, restored, file); err == nil || facts.inheritedReads != 0 {
		t.Fatal("historical pin borrowed for fresh input", err)
	}
	digest, _ := canonical.Digest()
	canonical.ResourceID = "plan-two"
	other, _ := canonical.Digest()
	if digest == other {
		t.Fatal("concurrent plan pinsets collided")
	}
	canonical.CarriedAssets = &ids
	if _, err := p.Canonical(canonical); err == nil {
		t.Fatal("independent input allowed carried authorization")
	}
}
