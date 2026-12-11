package project

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

type selectedFacts struct {
	linked, inherited bool
	err               error
	inheritedReads    int
}

func (f *selectedFacts) LinkedLibraryFile(context.Context, string, string) (bool, error) {
	return f.linked, f.err
}
func (f *selectedFacts) InheritedFile(context.Context, string) (bool, error) {
	f.inheritedReads++
	return f.inherited, f.err
}
func TestCanvasSelectedScopeUsesOwnedPlacementOrEarlierPins(t *testing.T) {
	ctx := context.Background()
	p := ReferencePolicy{}
	metadata, carried := []string{"file"}, []string{}
	change := assets.ReferenceChange{RequestID: "request", Kind: "canvas", ResourceID: "project", Expected: 0, Assets: []string{"file"}, MetadataAssets: &metadata, CarriedAssets: &carried}
	if _, err := p.Canonical(change); err != nil {
		t.Fatal(err)
	}
	file := assets.Asset{ID: "file"}
	for _, mode := range []string{"owned-project", "wrong-project", "other-application", "linked-library", "unlinked-library", "carried-inherited", "new-not-inherited", "history-unavailable", "storage-failure"} {
		t.Run(mode, func(t *testing.T) {
			a := file
			c := change
			facts := &selectedFacts{}
			switch mode {
			case "owned-project":
				a.ProjectID = sql.NullString{String: "project", Valid: true}
			case "wrong-project":
				a.ProjectID = sql.NullString{String: "other", Valid: true}
			case "other-application":
				a.VideoProjectID = sql.NullString{String: "project", Valid: true}
				facts.linked = true
			case "linked-library":
				facts.linked = true
			case "carried-inherited":
				c.CarriedAssets = &[]string{"file"}
				facts.inherited = true
			case "new-not-inherited":
				facts.inherited = true
			case "history-unavailable":
				c.CarriedAssets = &[]string{"file"}
			case "storage-failure":
				c.CarriedAssets = &[]string{"file"}
				facts.err = errors.New("unavailable ledger")
			}
			err := p.ValidateSelectedAsset(ctx, facts, c, a)
			allowed := mode == "owned-project" || mode == "linked-library" || mode == "carried-inherited"
			if allowed != (err == nil) {
				t.Fatal(mode, err)
			}
			if mode == "new-not-inherited" && facts.inheritedReads != 0 {
				t.Fatal("new attachment borrowed historical pin")
			}
			if mode == "history-unavailable" && !p.CarryUnavailable(c, "file", err) {
				t.Fatal("trusted historical unavailable reference cannot survive")
			}
			if mode == "storage-failure" && p.CarryUnavailable(c, "file", err) {
				t.Fatal("failed fact query became an absent file")
			}
		})
	}
	if p.CarryUnavailable(change, "file", fault.New(404, "not_found", "")) {
		t.Fatal("new missing reference became carried")
	}
	change.MetadataAssets = nil
	if _, err := p.Canonical(change); err == nil {
		t.Fatal("half selected contract accepted")
	}
}

func TestGenerationReferencesRequireCurrentProjectOrLinkedOriginals(t *testing.T) {
	policy := ReferencePolicy{}
	metadata, carried := []string{"file"}, []string{}
	change := assets.ReferenceChange{RequestID: "generation-request", Kind: "generation", ResourceID: "project", Expected: -1, Assets: []string{"file"}, MetadataAssets: &metadata, CarriedAssets: &carried}
	if _, err := policy.Canonical(change); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"owned", "linked", "historical", "foreign-project", "foreign-app", "missing"} {
		t.Run(mode, func(t *testing.T) {
			current := change
			facts := &selectedFacts{}
			file := assets.Asset{ID: "file"}
			switch mode {
			case "owned":
				file.ProjectID = sql.NullString{String: "project", Valid: true}
			case "linked":
				facts.linked = true
			case "historical":
				facts.inherited = true
				current.CarriedAssets = &[]string{"file"}
			case "foreign-project":
				facts.linked = true
				file.ProjectID = sql.NullString{String: "foreign", Valid: true}
			case "foreign-app":
				facts.linked = true
				file.VideoProjectID = sql.NullString{String: "project", Valid: true}
			}
			err := policy.ValidateSelectedAsset(context.Background(), facts, current, file)
			if (err == nil) != (mode == "owned" || mode == "linked") {
				t.Fatal(mode, err)
			}
			if facts.inheritedReads != 0 {
				t.Fatal("paid input borrowed historical pin")
			}
			if policy.CarryUnavailable(current, "file", fault.New(404, "not_found", "")) {
				t.Fatal("missing paid original was carried")
			}
		})
	}
	for _, change := range []assets.ReferenceChange{{RequestID: "request", Kind: "generation", ResourceID: "project", Expected: -1}, {RequestID: "request", Kind: "generation", ResourceID: "project", Expected: -1, Assets: []string{"file"}, MetadataAssets: &[]string{}, CarriedAssets: &carried}, {RequestID: "request", Kind: "generation", ResourceID: "project", Expected: -1, Assets: []string{"file"}, MetadataAssets: &metadata, CarriedAssets: &metadata}} {
		if _, err := policy.Canonical(change); err == nil {
			t.Fatal("unverified paid input contract accepted")
		}
	}
}
