package schema

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestHistoricalCleanupFencesArePreserved(t *testing.T) {
	// This digest was independently verified against the frozen provider ledger.
	const expected = "2ead4dd84673505894571293f1aa742c106e2b8ee27e675bd141fcfdee4fda75"
	found := false
	for _, m := range Registries()["visual"] {
		if m.ID == "0024_visual_card_cleanup" {
			found = true
			if m.Checksum() != expected {
				t.Fatal("dynamic cleanup SQL differs from registered historical migration")
			}
		}
	}
	if !found {
		t.Fatal("missing cleanup migration")
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	os.Chmod(root, 0700)
	ctx := context.Background()
	if err := Initialize(ctx, root); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, root, "visual")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, table := range []string{"visual_asset_cards", "visual_canvas_documents", "visual_previs_scenes", "visual_scripts", "visual_storyboards", "visual_creation_links", "visual_generation_tasks", "visual_generation_batches", "visual_node_outputs"} {
		for _, event := range []string{"insert", "update"} {
			var count int
			if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name=? AND instr(sql,'visual_card_media_cleanup')>0", table+"_cleanup_"+event).Scan(&count); err != nil || count != 1 {
				t.Fatal("persisted media cleanup fence missing", table, event, err)
			}
		}
	}
}
