package storage

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
)

func TestGenerationOriginalSnapshotBindsActualBytesAndRefusesNewRevision(t *testing.T) {
	projects, _, db, originals, in, _ := generationOriginalFixture(t)
	ctx := context.Background()
	fresh := func(context.Context) error { return nil }
	counts := map[string]int{}
	for _, table := range []string{"asset_reference_sets", "asset_reference_intents", "asset_prepared_pins", "asset_reference_pins"} {
		counts[table] = originalRowCount(t, db, table)
	}
	facts, err := originals.Freeze(ctx, in.Owner, in.Project, "plan", []string{in.AssetID}, fresh)
	if err != nil || len(facts) != 1 || facts[0].SHA256 != in.SHA256 || facts[0].Revision != in.Revision {
		t.Fatal(facts, err)
	}
	raw, _ := json.Marshal(map[string]any{"kind": "image", "model_id": "model", "prompt": "render", "reference_asset_id": in.AssetID})
	r, err := generationinput.Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := projects.PrepareGenerationSnapshot(ctx, in.Owner, in.Project, raw, generationinput.DefaultRules())
	if err != nil {
		t.Fatal(err)
	}
	plan, err := generation.Build(in.Project, protocol.GenerationModel{ModelID: "model", ProviderID: "provider", ProviderKind: "openai", ProviderName: "provider", ModelSlug: "model"}, r, snapshot, 1)
	if err != nil {
		t.Fatal(err)
	}
	plan, err = plan.BindOriginals(facts)
	if err != nil {
		t.Fatal(err)
	}
	if err := originals.CheckFrozen(ctx, plan, fresh); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"asset_reference_sets", "asset_reference_intents", "asset_prepared_pins", "asset_reference_pins"} {
		if originalRowCount(t, db, table) != counts[table] {
			t.Fatal("snapshot minted retention", table)
		}
	}
	if _, err := db.Exec(`UPDATE visual_assets SET revision=revision+1 WHERE id=?`, in.AssetID); err != nil {
		t.Fatal(err)
	}
	if err := originals.CheckFrozen(ctx, plan, fresh); err == nil {
		t.Fatal("same ID newer original substituted after upload")
	}
}

func TestGenerationOriginalSnapshotDeniesLateRevocationAndUnlink(t *testing.T) {
	_, _, db, originals, in, _ := generationOriginalFixture(t)
	denied := errors.New("revoked original actor")
	calls := 0
	fresh := func(context.Context) error {
		calls++
		if calls == 3 {
			return denied
		}
		return nil
	}
	if facts, err := originals.Freeze(context.Background(), in.Owner, in.Project, "plan", []string{in.AssetID}, fresh); !errors.Is(err, denied) || facts != nil {
		t.Fatal("late actor revocation exposed frozen original", facts, err)
	}
	if _, err := db.Exec(`DELETE FROM asset_visual_project_links WHERE id='generation-current'`); err != nil {
		t.Fatal(err)
	}
	if facts, err := originals.Freeze(context.Background(), in.Owner, in.Project, "plan", []string{in.AssetID}, func(context.Context) error { return nil }); err == nil || facts != nil {
		t.Fatal("historical upload granted unlinked original", err)
	}
}
