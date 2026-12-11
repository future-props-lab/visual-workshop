package migration

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/visual-workshop/internal/schema"
)

func pausedVisualRoot(t *testing.T, parent string) string {
	t.Helper()
	root := filepath.Join(parent, "bound-visual")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := schema.Initialize(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]any{
		"go-owner.json": map[string]any{"schema_version": 1, "application_id": sourceBusinessProvider, "runtime": "go", "instance": "original-visual-instance", "installation_bound": true},
		"identity.json": apphost.IdentityConfig{Origin: "http://127.0.0.1:19310", ID: sourceBusinessProvider, Token: strings.Repeat("s", 43)},
		"go-installation.json": struct {
			Schema     int    `json:"schema_version"`
			CoreOrigin string `json:"core_origin"`
			protocol.InstallationBinding
		}{1, "http://127.0.0.1:19310", protocol.InstallationBinding{ApplicationID: sourceBusinessProvider, ApplicationOrigin: "http://127.0.0.1:9361", AccountID: "owner-a", BridgeID: "original-bridge"}},
		".storage-paused": map[string]string{"reason": "source-import"},
	} {
		if err := privatefile.JSON(filepath.Join(root, name), data); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestSourceBusinessAssemblyPreservesEmptyBackupAndReconcilesInterruptedCheckpoint(t *testing.T) {
	ctx := context.Background()
	r := fixture(t, nil)
	preserved, err := StageSourceBusiness(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	root := pausedVisualRoot(t, filepath.Dir(r.StageRoot))
	before, err := fileHash(ctx, filepath.Join(root, "visual/service.db"))
	if err != nil {
		t.Fatal(err)
	}
	assembled, err := AssembleSourceBusiness(ctx, r, root)
	if err != nil {
		t.Fatal(err)
	}
	if assembled.State != "business_staged" || assembled.AccountID != "owner-a" || assembled.TargetSHA256 != preserved.TargetSHA256 || assembled.EmptySHA256 != before.SHA256 {
		t.Fatal("assembly binding")
	}
	db, err := schema.Open(ctx, root, "visual")
	if err != nil {
		t.Fatal(err)
	}
	var count int
	err = db.QueryRow("SELECT count(*) FROM visual_workshop_projects").Scan(&count)
	db.Close()
	if err != nil || count != 2 {
		t.Fatal("history discarded", count, err)
	}
	backup, err := fileHash(ctx, filepath.Join(root, "visual-source-empty.db"))
	if err != nil || backup.SHA256 != before.SHA256 {
		t.Fatal("empty predecessor not preserved")
	}
	// Model a lost acknowledgement after replacing the DB but before the final
	// checkpoint. Retry must recognize exact bytes, without replaying migrations.
	assembled.State = "preparing"
	privatefile.JSON(filepath.Join(root, businessAssemblyRecord), assembled)
	retry, err := AssembleSourceBusiness(ctx, r, root)
	if err != nil || retry.TargetSHA256 != assembled.TargetSHA256 || retry.State != "business_staged" {
		t.Fatal("interrupted retry", err)
	}
	if _, err = os.Stat(filepath.Join(root, ".storage-paused")); err != nil {
		t.Fatal("assembly activated application")
	}
}
func TestSourceBusinessAssemblyRefusesExistingNonemptyApplication(t *testing.T) {
	ctx := context.Background()
	r := fixture(t, nil)
	if _, err := StageSourceBusiness(ctx, r); err != nil {
		t.Fatal(err)
	}
	root := pausedVisualRoot(t, filepath.Dir(r.StageRoot))
	db, err := schema.Open(ctx, root, "visual")
	if err != nil {
		t.Fatal(err)
	}
	sourceRow(t, db, "visual_workshop_projects", map[string]any{"id": "existing-local", "owner_user_id": "owner-a", "title": "saved work"})
	db.Close()
	before, _ := fileHash(ctx, filepath.Join(root, "visual/service.db"))
	if _, err = AssembleSourceBusiness(ctx, r, root); err == nil {
		t.Fatal("nonempty original overwritten")
	}
	after, _ := fileHash(ctx, before.Path)
	if before != after {
		t.Fatal("failed assembly damaged local work")
	}
	if _, err = os.Lstat(filepath.Join(root, businessAssemblyRecord)); !os.IsNotExist(err) {
		t.Fatal("nonempty target adopted")
	}
}
