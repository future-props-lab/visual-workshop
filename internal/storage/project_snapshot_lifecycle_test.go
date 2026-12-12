package storage

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
)

func snapshotWithoutAssets(t *testing.T) (*ProjectSnapshots, *os.File) {
	t.Helper()
	files, id, _ := projectFilesFixture(t)
	s := &ProjectSnapshots{Projects: files.Projects, Files: files, Temporary: files.StagingRoot}
	file, _, err := s.Export(t.Context(), "owner", id, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { projectarchive.Discard(file) })
	return s, file
}

func assertSnapshotReferences(t *testing.T, s *ProjectSnapshots, id string) {
	t.Helper()
	ctx := t.Context()
	var pending int
	if err := s.Projects.db.QueryRowContext(ctx, `SELECT count(*) FROM visual_canvas_reference_mutations WHERE state!='delivered'`).Scan(&pending); err != nil || pending != 0 {
		t.Errorf("pending canvas changes after import: %d, err=%v", pending, err)
	}
	canvas, err := s.Projects.Canvas(ctx, "owner", id)
	if err != nil {
		t.Fatal(err)
	}
	var revision int64
	if err := s.Files.DB.QueryRowContext(ctx, `SELECT resource_revision FROM asset_reference_sets WHERE owner_user_id='owner' AND service_id='visual' AND resource_kind='canvas' AND resource_id=?`, id).Scan(&revision); err != nil || revision != canvas.Revision {
		t.Errorf("canvas revision=%d, asset revision=%d, err=%v", canvas.Revision, revision, err)
	}
}

func TestSnapshotFirstEditAndReceiptAfterConcurrentImports(t *testing.T) {
	s, file := snapshotWithoutAssets(t)
	ctx := t.Context()
	type result struct {
		id  string
		err error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			<-start
			value, _, err := s.Import(ctx, "owner", file, projectFresh)
			results <- result{value.ID, err}
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || first.id == "" || first.id != second.id {
		t.Fatal(first, second)
	}
	assertSnapshotReferences(t, s, first.id)
	saved, err := s.Projects.PutCanvas(ctx, "owner", first.id, textCanvasInput(t, 0, "首次编辑"), projectFresh)
	if err != nil || saved.Revision != 1 {
		t.Fatal("cannot edit imported canvas", err)
	}
	again, _, err := s.Import(ctx, "owner", file, projectFresh)
	if err != nil || again.ID != first.id {
		t.Fatal("receipt lost after edit", err)
	}
	rev, err := s.Projects.Canvas(ctx, "owner", again.ID)
	if err != nil || rev.Revision != saved.Revision || string(rev.Nodes) != string(saved.Nodes) {
		t.Fatal("retry overwrote first edit", err)
	}
}

func TestSnapshotRevocationInsideBusinessTransaction(t *testing.T) {
	s, file := snapshotWithoutAssets(t)
	ctx := t.Context()
	revoked := errors.New("revoked")
	writes := 0
	fresh := func(context.Context) error {
		if s.Projects.db.Stats().InUse != 0 {
			writes++
			if writes == 2 {
				return revoked
			}
		}
		return nil
	}
	if value, warnings, err := s.Import(ctx, "owner", file, fresh); !errors.Is(err, revoked) || value.ID != "" || len(warnings) != 0 {
		t.Fatal("revoked transaction returned a receipt", err)
	}
	saved, _, err := s.Import(ctx, "owner", file, projectFresh)
	if err != nil || saved.ID == "" {
		t.Fatal("authorized retry failed", err)
	}
	assertSnapshotReferences(t, s, saved.ID)
}

func TestSnapshotFolderRecoveryChecksStoredIdentity(t *testing.T) {
	s, _, _, p, _ := snapshotFixture(t)
	ctx := t.Context()
	parent := "parent"
	nested := []projectFolderRecord{{ID: "child", Parent: &parent, Name: "子目录"}, {ID: parent, Name: "父目录"}}
	folders, err := orderedFolders(nested)
	if err != nil || len(folders) != 2 || folders[0].ID != parent {
		t.Fatal("order", folders, err)
	}
	importFolders := func() (map[string]string, error) {
		return s.Files.restoreProjectFolders(ctx, "owner", p, "digest", folders)
	}
	if _, err := s.Files.DB.ExecContext(ctx, `CREATE TRIGGER skip_folder BEFORE INSERT ON visual_asset_folders WHEN NEW.name='子目录' BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := importFolders(); err == nil {
		t.Fatal("ignored folder accepted")
	}
	var count int
	if err := s.Files.DB.QueryRowContext(ctx, "SELECT count(*) FROM visual_asset_folders WHERE project_id=?", p).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial folder tree persisted", count, err)
	}
	if _, err := s.Files.DB.ExecContext(ctx, "DROP TRIGGER skip_folder"); err != nil {
		t.Fatal(err)
	}
	saved, err := importFolders()
	if err != nil {
		t.Fatal(err)
	}
	again, err := importFolders()
	if err != nil || again["child"] == "" || again["child"] != saved["child"] {
		t.Fatal("matching folder was not reusable", err)
	}
	if _, err := s.Files.DB.ExecContext(ctx, "UPDATE visual_asset_folders SET name='已改名' WHERE id=?", saved["child"]); err != nil {
		t.Fatal(err)
	}
	if _, err := importFolders(); err == nil {
		t.Fatal("changed folder accepted")
	}
}

func TestSnapshotRetryDeliversCommittedReferences(t *testing.T) {
	s, file := snapshotWithoutAssets(t)
	db := s.Projects.db
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER stop_delivery BEFORE UPDATE OF state ON visual_canvas_reference_mutations WHEN OLD.state='commit' AND NEW.state='delivered' BEGIN SELECT RAISE(ABORT,'delivery interrupted'); END`); err != nil {
		t.Fatal(err)
	}
	if value, _, err := s.Import(ctx, "owner", file, projectFresh); err == nil || value.ID != "" {
		t.Fatal("delivery failure reported success", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM visual_canvas_reference_mutations WHERE state='commit'").Scan(&count); err != nil || count != 1 {
		t.Fatal("missing durable decision", count, err)
	}
	if _, err := db.ExecContext(ctx, `DROP TRIGGER stop_delivery`); err != nil {
		t.Fatal(err)
	}
	saved, _, err := s.Import(ctx, "owner", file, projectFresh)
	if err != nil || saved.ID == "" {
		t.Fatal("commit recovery failed", err)
	}
	assertSnapshotReferences(t, s, saved.ID)
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM visual_workshop_projects WHERE owner_user_id='owner'").Scan(&count); err != nil || count != 2 {
		t.Fatal("retry created an extra project", count, err)
	}
}

func TestSnapshotFolderValidationRejectsAmbiguousGraphs(t *testing.T) {
	id := "a"
	other := "b"
	for _, input := range [][]projectFolderRecord{
		{{ID: id, Name: "1"}, {ID: id, Name: "2"}},
		{{ID: id, Name: "1", Parent: &other}},
		{{ID: id, Name: "1", Parent: &id}},
		{{ID: id, Name: "1", Parent: &other}, {ID: other, Name: "2", Parent: &id}},
		{{ID: id, Name: "  "}},
	} {
		if _, err := orderedFolders(input); err == nil {
			t.Fatal("invalid graph accepted", input)
		}
	}
}

func TestSnapshotMissingAuthorizationIsNotAccess(t *testing.T) {
	s, file := snapshotWithoutAssets(t)
	ctx := t.Context()
	if value, _, err := s.Import(ctx, "owner", file, nil); err == nil || value.ID != "" {
		t.Fatal("missing import authorization")
	}
	item, _, err := s.Import(ctx, "owner", file, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	if download, _, err := s.Export(ctx, "owner", item.ID, nil); err == nil || download != nil {
		t.Fatal("missing export authorization")
	}
}
