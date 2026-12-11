package migration

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/sourcebusiness"
)

func TestVisualSidefilesArchiveIsProviderOwnedAndIndependentOfFrozenSource(t *testing.T) {
	ctx := context.Background()
	r := fixture(t, nil)
	path := filepath.Join(filepath.Dir(r.Database.Path), "copy-evidence.bin")
	body := []byte{0, 255, 42}
	if err := os.WriteFile(path, body, 0400); err != nil {
		t.Fatal(err)
	}
	extra, err := fileHash(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(r.Manifest.Path)
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	json.Unmarshal(raw, &manifest)
	relative, _ := filepath.Rel(r.SnapshotRoot, path)
	manifest["files"].(map[string]any)[filepath.ToSlash(relative)] = map[string]any{"bytes": extra.Bytes, "sha256": extra.SHA256, "mode": 0600}
	raw, _ = json.Marshal(manifest)
	os.WriteFile(r.Manifest.Path, raw, 0600)
	r.Manifest, err = fileHash(ctx, r.Manifest.Path)
	if err != nil {
		t.Fatal(err)
	}
	r.BundleID = r.Manifest.SHA256
	if _, err = StageSourceBusiness(ctx, r); err != nil {
		t.Fatal(err)
	}
	root := pausedVisualRoot(t, filepath.Dir(r.StageRoot))
	if _, err = AssembleSourceBusiness(ctx, r, root); err != nil {
		t.Fatal(err)
	}
	os.Chmod(filepath.Dir(r.Database.Path), 0500)
	os.Chmod(r.SnapshotRoot, 0500)
	t.Cleanup(func() { os.Chmod(r.SnapshotRoot, 0700); os.Chmod(filepath.Dir(r.Database.Path), 0700) })
	receipt, err := PreserveSourceSidefiles(ctx, r, root)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.State != "preserved_only" || receipt.Files != 1 || receipt.Bytes != int64(len(body)) {
		t.Fatal("sidefile closure")
	}
	saved, err := os.ReadFile(filepath.Join(root, "source-sidefiles/files/copy-evidence.bin"))
	if err != nil || string(saved) != string(body) {
		t.Fatal("sidefile bytes lost")
	}
	if _, err = os.Stat(filepath.Join(root, "source-sidefiles/files/service.db")); !os.IsNotExist(err) {
		t.Fatal("business database duplicated into sidefiles")
	}
	// Runtime verification uses its own sealed artifact, never the old source.
	if _, err = sourcebusiness.VerifyTree(ctx, filepath.Join(root, "source-sidefiles"), receipt.PlanSHA256); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(root, ".storage-paused")); err != nil {
		t.Fatal("sidefile preservation activated application")
	}
}
