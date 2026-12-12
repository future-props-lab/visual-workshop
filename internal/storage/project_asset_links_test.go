package storage

import (
	"context"
	"errors"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func assetLinksFixture(t *testing.T) (ProjectAssetLinks, *ProjectFiles, string, []byte) {
	t.Helper()
	files, projectID, data := projectFilesFixture(t)
	return ProjectAssetLinks{DB: files.DB, Projects: files.Projects, Files: files}, files, projectID, data
}

func libraryAsset(t *testing.T, files *ProjectFiles, request string, data []byte) assets.File {
	t.Helper()
	file, err := files.Originals.UploadLibrary(context.Background(), "owner", assets.Upload{RequestID: request, Filename: "图.png", MIME: "image/png", Data: data, MaxBytes: 200 << 20})
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func referenceProblem(t *testing.T, err error, code string) *fault.Error {
	t.Helper()
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
	return problem
}

func TestAssetReferenceCreateIsIdempotentAndLibraryScoped(t *testing.T) {
	links, files, projectID, data := assetLinksFixture(t)
	ctx := context.Background()
	image := libraryAsset(t, files, "library-image", data)
	out, err := links.CreateReference(ctx, "owner", projectID, AssetReferenceInput{AssetID: image.ID}, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	if out.Source != "library" || !out.IsReference || out.ReferenceID == nil || out.Revision != 0 || out.ProjectID == nil || *out.ProjectID != projectID {
		t.Fatal(out)
	}
	if out.DisplayName != "图" {
		t.Fatal(out.DisplayName)
	}
	replay, err := links.CreateReference(ctx, "owner", projectID, AssetReferenceInput{AssetID: image.ID}, projectFresh)
	if err != nil || replay.ReferenceID == nil || *replay.ReferenceID != *out.ReferenceID {
		t.Fatal(replay, err)
	}
	projectImage := uploadProjectImage(t, files, projectID, "project-image", data)
	if _, err := links.CreateReference(ctx, "owner", projectID, AssetReferenceInput{AssetID: projectImage}, projectFresh); err == nil {
		t.Fatal("project asset accepted as library reference")
	} else {
		referenceProblem(t, err, "scope_mismatch")
	}
}

func TestAssetReferencePatchAndDeleteKeepRevisionCAS(t *testing.T) {
	links, files, projectID, data := assetLinksFixture(t)
	ctx := context.Background()
	image := libraryAsset(t, files, "library-patch", data)
	created, err := links.CreateReference(ctx, "owner", projectID, AssetReferenceInput{AssetID: image.ID}, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := files.DB.Exec(`INSERT INTO visual_asset_folders(id,owner_user_id,project_id,parent_id,name,revision,created_at,updated_at) VALUES('folder-a','owner',?,NULL,'素材',0,?,?)`, projectID, stamp(), stamp()); err != nil {
		t.Fatal(err)
	}
	name := "新名字.png"
	folder := "folder-a"
	patched, err := links.PatchReference(ctx, "owner", projectID, *created.ReferenceID, AssetReferencePatch{Expected: 0, DisplayName: &name, FolderID: &folder}, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	if patched.Revision != 1 || patched.DisplayName != "新名字" || patched.FolderID == nil || *patched.FolderID != folder {
		t.Fatal(patched)
	}
	if _, err := links.PatchReference(ctx, "owner", projectID, *created.ReferenceID, AssetReferencePatch{Expected: 0, DisplayName: &name}, projectFresh); err == nil {
		t.Fatal("stale patch accepted")
	} else {
		problem := referenceProblem(t, err, "revision_conflict")
		if len(problem.Current) == 0 {
			t.Fatal("conflict missing current asset")
		}
	}
	if _, err := links.PatchReference(ctx, "owner", projectID, *created.ReferenceID, AssetReferencePatch{Expected: 1, FolderID: &folder, MoveToRoot: true}, projectFresh); err == nil {
		t.Fatal("folder and move_to_root accepted together")
	}
	moved, err := links.PatchReference(ctx, "owner", projectID, *created.ReferenceID, AssetReferencePatch{Expected: 1, MoveToRoot: true}, projectFresh)
	if err != nil || moved.FolderID != nil || moved.Revision != 2 {
		t.Fatal(moved, err)
	}
	if _, err := links.DeleteReference(ctx, "owner", projectID, *created.ReferenceID, 1, projectFresh); err == nil {
		t.Fatal("stale delete accepted")
	} else {
		referenceProblem(t, err, "revision_conflict")
	}
	if _, err := links.DeleteReference(ctx, "owner", projectID, *created.ReferenceID, 2, projectFresh); err != nil {
		t.Fatal(err)
	}
	if _, err := links.DeleteReference(ctx, "owner", projectID, *created.ReferenceID, 2, projectFresh); err == nil {
		t.Fatal("missing reference delete accepted")
	} else {
		referenceProblem(t, err, "not_found")
	}
	var count int
	if err := files.DB.QueryRow(`SELECT count(*) FROM asset_visual_project_links WHERE project_id=?`, projectID).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}

func TestAssetImportsLinkLibraryAndCopyProjectOriginals(t *testing.T) {
	links, files, projectID, data := assetLinksFixture(t)
	ctx := context.Background()
	first := libraryAsset(t, files, "library-import-1", data)
	second := libraryAsset(t, files, "library-import-2", data)
	items, err := links.ImportAssets(ctx, "owner", projectID, "library", AssetImportInput{SourceScope: "library", AssetIDs: []string{first.ID, second.ID}}, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ID != first.ID || items[1].ID != second.ID || !items[0].IsReference || items[0].Source != "library" {
		t.Fatal(items)
	}
	replay, err := links.ImportAssets(ctx, "owner", projectID, "link-replay", AssetImportInput{SourceScope: "library", AssetIDs: []string{first.ID}}, projectFresh)
	if err != nil || replay[0].ReferenceID == nil || *replay[0].ReferenceID != *items[0].ReferenceID {
		t.Fatal(replay, err)
	}

	source, err := files.Projects.Create(ctx, "owner", "source-project", project.CreateInput{Title: "来源", Kind: "canvas"}, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	original := uploadProjectImage(t, files, source.ID, "source-image", data)
	copied, err := links.ImportAssets(ctx, "owner", projectID, "copy", AssetImportInput{SourceScope: "project", SourceProjectID: &source.ID, AssetIDs: []string{original}}, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	if len(copied) != 1 || copied[0].ID == original || copied[0].ProjectID == nil || *copied[0].ProjectID != projectID || copied[0].Source != "project" {
		t.Fatal(copied)
	}
	content, _, err := files.Originals.Content(ctx, "owner", copied[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	content.Close()
	if _, err := links.ImportAssets(ctx, "owner", projectID, "same-project", AssetImportInput{SourceScope: "project", SourceProjectID: &projectID, AssetIDs: []string{original}}, projectFresh); err == nil {
		t.Fatal("self import accepted")
	} else {
		referenceProblem(t, err, "scope_mismatch")
	}
	if _, err := links.ImportAssets(ctx, "owner", projectID, "wrong-source", AssetImportInput{SourceScope: "project", SourceProjectID: &source.ID, AssetIDs: []string{first.ID}}, projectFresh); err == nil {
		t.Fatal("foreign project asset accepted")
	} else {
		referenceProblem(t, err, "scope_mismatch")
	}
	if _, err := links.ImportAssets(ctx, "owner", projectID, "not-library", AssetImportInput{SourceScope: "library", AssetIDs: []string{original}}, projectFresh); err == nil {
		t.Fatal("project asset accepted as library import")
	} else {
		referenceProblem(t, err, "scope_mismatch")
	}
}
