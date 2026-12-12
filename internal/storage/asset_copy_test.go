package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func libraryCount(t *testing.T, files *ProjectFiles) int {
	t.Helper()
	var count int
	if err := files.DB.QueryRow("SELECT COUNT(*) FROM visual_assets WHERE project_id IS NULL").Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}
func TestLibraryImportCopiesOriginalsInOrderAndReconcilesARepeatedWrite(t *testing.T) {
	ctx := t.Context()
	links, files, project, data := assetLinksFixture(t)
	a, err := files.UploadProject(ctx, "owner", project, projectInput(data, "a"), projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	b, err := files.UploadProject(ctx, "owner", project, projectInput(data, "b"), projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	folder, err := files.Originals.CreateLibraryFolder(ctx, "owner", "配图", nil)
	if err != nil {
		t.Fatal(err)
	}
	input := LibraryImportInput{SourceProjectID: project, AssetIDs: []string{b.ID, a.ID}, DisplayNames: map[string]string{b.ID: "设定.png"}, FolderID: &folder.ID}
	result, err := links.ImportToLibrary(ctx, "owner", "stable", input, projectFresh)
	if err != nil || len(result) != 2 {
		t.Fatal(err, len(result))
	}
	if result[0].DisplayName != "设定" || result[1].DisplayName != a.DisplayName || result[0].ID == result[1].ID {
		t.Fatal(result)
	}
	for i, copy := range result {
		if copy.ID == input.AssetIDs[i] || copy.IsReference || copy.Source != "library" || copy.ProjectID != nil || copy.FolderID == nil || *copy.FolderID != folder.ID {
			t.Fatal(copy)
		}
		fd, record, e := files.Originals.Content(ctx, "owner", copy.ID)
		if e != nil {
			t.Fatal(e)
		}
		stored, e := io.ReadAll(fd)
		fd.Close()
		if e != nil || !bytes.Equal(stored, data) || !libraryOriginal(record) {
			t.Fatal("copied bytes changed")
		}
		src, e := files.Originals.Describe(ctx, "owner", input.AssetIDs[i])
		if e != nil || !assetInProject(src, project) || src.StorageKey == record.StorageKey {
			t.Fatal("source changed")
		}
	}
	prior, err := links.ImportToLibrary(ctx, "owner", "stable", input, projectFresh)
	if err != nil || len(prior) != 2 || prior[0].ID != result[0].ID || prior[1].ID != result[1].ID || libraryCount(t, files) != 2 {
		t.Fatal("duplicate", err, prior)
	}
	input.AssetIDs = []string{a.ID, b.ID}
	_, err = links.ImportToLibrary(ctx, "owner", "stable", input, projectFresh)
	referenceProblem(t, err, "idempotency_conflict")
	input.AssetIDs = []string{b.ID, a.ID}
	if err = files.Originals.DeleteLibraryFile(ctx, "owner", result[0].ID, 0); err != nil {
		t.Fatal(err)
	}
	if _, err = links.ImportToLibrary(ctx, "owner", "stable", input, projectFresh); err == nil || libraryCount(t, files) != 1 {
		t.Fatal("lost target silently re-created")
	}
}

func TestLibraryImportRejectsWrongSourcesFoldersAndLosingAccessWithoutPartialWrites(t *testing.T) {
	ctx := t.Context()
	links, files, project, data := assetLinksFixture(t)
	asset, err := files.UploadProject(ctx, "owner", project, projectInput(data, "a"), projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	ordinary := libraryAsset(t, files, "ordinary", data)
	foreign, err := files.Originals.CreateLibraryFolder(ctx, "other", "other", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []LibraryImportInput{
		{SourceProjectID: project, AssetIDs: []string{}},
		{SourceProjectID: project, AssetIDs: []string{asset.ID, asset.ID}},
		{SourceProjectID: project, AssetIDs: []string{asset.ID, "missing"}},
		{SourceProjectID: project, AssetIDs: []string{asset.ID, ordinary.ID}},
		{SourceProjectID: project, AssetIDs: []string{asset.ID}, DisplayNames: map[string]string{"other": "不匹配"}},
		{SourceProjectID: project, AssetIDs: []string{asset.ID}, DisplayNames: map[string]string{asset.ID: " "}},
		{SourceProjectID: project, AssetIDs: []string{asset.ID}, FolderID: &foreign.ID},
	} {
		if _, err = links.ImportToLibrary(ctx, "owner", "failed", in, projectFresh); err == nil || libraryCount(t, files) != 1 {
			t.Fatal("accepted invalid import", in)
		}
	}
	input := LibraryImportInput{SourceProjectID: project, AssetIDs: []string{asset.ID}}
	if _, err = links.ImportToLibrary(ctx, "other", "failed", input, projectFresh); err == nil {
		t.Fatal("cross-account import")
	}
	revoked := errors.New("expired")
	calls := 0
	_, err = links.ImportToLibrary(ctx, "owner", "interrupted", input, func(context.Context) error {
		calls++
		if calls >= 4 {
			return revoked
		}
		return nil
	})
	if !errors.Is(err, revoked) || libraryCount(t, files) != 1 {
		t.Fatal("late revocation", calls, err)
	}
}

func TestLibraryImportRollsBackTheWholeSelectionOnPublicationFailure(t *testing.T) {
	ctx := t.Context()
	links, files, project, data := assetLinksFixture(t)
	var ids []string
	for _, op := range []string{"first", "second"} {
		file, err := files.UploadProject(ctx, "owner", project, projectInput(data, op), projectFresh)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, file.ID)
	}
	if _, err := files.DB.Exec("CREATE TRIGGER refuse_second BEFORE INSERT ON visual_assets WHEN NEW.display_name='block' BEGIN SELECT RAISE(ABORT, 'reject'); END"); err != nil {
		t.Fatal(err)
	}
	input := LibraryImportInput{SourceProjectID: project, AssetIDs: ids, DisplayNames: map[string]string{ids[1]: "block"}}
	if _, err := links.ImportToLibrary(ctx, "owner", "again", input, projectFresh); err == nil || libraryCount(t, files) != 0 {
		t.Fatal("partial publication", err)
	}
	if _, err := files.DB.Exec("DROP TRIGGER refuse_second"); err != nil {
		t.Fatal(err)
	}
	result, err := links.ImportToLibrary(ctx, "owner", "again", input, projectFresh)
	if err != nil || len(result) != 2 || libraryCount(t, files) != 2 {
		t.Fatal("lost rollback or replay", err)
	}
}

func TestLibraryImportConcurrentRequestsPublishOneCopy(t *testing.T) {
	links, files, project, data := assetLinksFixture(t)
	ctx := t.Context()
	asset, err := files.UploadProject(ctx, "owner", project, projectInput(data, "source"), projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	input := LibraryImportInput{SourceProjectID: project, AssetIDs: []string{asset.ID}}
	type outcome struct {
		files []assets.File
		err   error
	}
	results := make(chan outcome, 2)
	ready := make(chan struct{}, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			checks := 0
			copies, e := links.ImportToLibrary(ctx, "owner", "concurrent", input, func(context.Context) error {
				checks++
				if checks == 2 {
					ready <- struct{}{}
					<-start
				}
				return nil
			})
			results <- outcome{copies, e}
		}()
	}
	for range 2 {
		select {
		case <-ready:
		case early := <-results:
			close(start)
			t.Fatal("import failed before both writers reached staging", early.err)
		case <-time.After(10 * time.Second):
			close(start)
			t.Fatal("second writer did not reach staging")
		}
	}
	close(start)
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || len(first.files) != 1 || len(second.files) != 1 || first.files[0].ID != second.files[0].ID || libraryCount(t, files) != 1 {
		t.Fatal("divergent receipts", first, second)
	}
}

func TestLibraryImportVerifiesOriginalBytesWhenReconcilingAnUnconfirmedResponse(t *testing.T) {
	ctx := t.Context()
	links, files, project, data := assetLinksFixture(t)
	source, err := files.UploadProject(ctx, "owner", project, projectInput(data, "a"), projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	in := LibraryImportInput{SourceProjectID: project, AssetIDs: []string{source.ID}}
	lost := errors.New("client disconnected")
	checks := 0
	_, err = links.ImportToLibrary(ctx, "owner", "lost", in, func(context.Context) error {
		checks++
		if checks == 5 {
			return lost
		}
		return nil
	})
	if !errors.Is(err, lost) || libraryCount(t, files) != 1 {
		t.Fatal(checks, err)
	}
	got, err := links.ImportToLibrary(ctx, "owner", "lost", in, projectFresh)
	if err != nil || len(got) != 1 || libraryCount(t, files) != 1 {
		t.Fatal(got, err)
	}
	fd, _, err := files.Originals.Content(ctx, "owner", got[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	name := fd.Name()
	fd.Close()
	damaged := bytes.Clone(data)
	damaged[len(damaged)-1] ^= 1
	if err = os.WriteFile(name, damaged, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = links.ImportToLibrary(ctx, "owner", "lost", in, projectFresh)
	if err == nil || libraryCount(t, files) != 1 {
		t.Fatal("same-length replacement returned as a valid receipt")
	}
	original, _, err := files.Originals.Content(ctx, "owner", source.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	contents, err := io.ReadAll(original)
	if err != nil || !bytes.Equal(contents, data) {
		t.Fatal("target shares source bytes")
	}
}

func TestProjectCopyRollsBackAndReplaysTheOrderedBatch(t *testing.T) {
	ctx := t.Context()
	links, files, target, data := assetLinksFixture(t)
	source, err := files.Projects.Create(ctx, "owner", "source-project", project.CreateInput{Title: "来源", Kind: "canvas"}, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	first := uploadProjectImage(t, files, source.ID, "src-1", data)
	second := uploadProjectImage(t, files, source.ID, "src-2", data)
	if _, err = files.DB.Exec("UPDATE visual_assets SET display_name='second' WHERE id=?", second); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		t.Helper()
		var n int
		if err := files.DB.QueryRow("SELECT count(*) FROM visual_assets WHERE project_id=?", target).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	in := AssetImportInput{SourceScope: "project", SourceProjectID: &source.ID, AssetIDs: []string{first, second}}
	if _, err = files.DB.Exec("CREATE TRIGGER reject_copy BEFORE INSERT ON visual_assets WHEN NEW.display_name='second' BEGIN SELECT RAISE(ABORT,'reject'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err = links.ImportAssets(ctx, "owner", target, "batch", in, projectFresh); err == nil || count() != 0 {
		t.Fatalf("partial project import after failed second insert: %d, %v", count(), err)
	}
	if _, err = files.DB.Exec("DROP TRIGGER reject_copy"); err != nil {
		t.Fatal(err)
	}
	copies, err := links.ImportAssets(ctx, "owner", target, "batch", in, projectFresh)
	if err != nil || len(copies) != 2 || copies[1].DisplayName != "second" || count() != 2 {
		t.Fatal(copies, err)
	}
	replay, err := links.ImportAssets(ctx, "owner", target, "batch", in, projectFresh)
	if err != nil || len(replay) != 2 || copies[0].ID != replay[0].ID || copies[1].ID != replay[1].ID || count() != 2 {
		t.Fatal("not replayed", replay, err)
	}

	_, err = links.ImportToLibrary(ctx, "owner", "batch", LibraryImportInput{SourceProjectID: source.ID, AssetIDs: in.AssetIDs}, projectFresh)
	referenceProblem(t, err, "idempotency_conflict")
	in.AssetIDs = []string{second, first}
	_, err = links.ImportAssets(ctx, "owner", target, "batch", in, projectFresh)
	referenceProblem(t, err, "idempotency_conflict")
	if count() != 2 || libraryCount(t, files) != 0 {
		t.Fatal("conflict produced a duplicate")
	}
}
