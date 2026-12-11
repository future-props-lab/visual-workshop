package migration

import (
	"database/sql"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	coreoriginals "github.com/future-props-lab/fpl-core/maintenance/originals"
)

func TestOrganizationSelectionRetainsOwnedEmptyFoldersAndOnlyVisualReferences(t *testing.T) {
	owner := "original"
	projects := map[string]string{"visual-project": owner, "another-project": "another-owner"}
	originals := map[string]assets.Asset{"base": {ID: "base", OwnerID: owner}, "linked": {ID: "linked", OwnerID: owner, FolderID: sql.NullString{String: "library", Valid: true}}, "pinned": {ID: "pinned", OwnerID: owner}, "video-only": {ID: "video-only", OwnerID: owner}}
	facts := []coreoriginals.OrganizationSnapshot{
		{Table: "visual_asset_folders", RowSHA256: "1", Folder: &coreoriginals.FolderSnapshot{ID: "library", OwnerID: owner}},
		{Table: "visual_asset_folders", RowSHA256: "2", Folder: &coreoriginals.FolderSnapshot{ID: "empty-visual", OwnerID: owner, ProjectID: sql.NullString{String: "visual-project", Valid: true}}},
		{Table: "visual_asset_folders", RowSHA256: "3", Folder: &coreoriginals.FolderSnapshot{ID: "unselected-library", OwnerID: owner}},
		{Table: "asset_visual_project_links", RowSHA256: "4", VisualLink: &coreoriginals.VisualLinkSnapshot{ID: "link", OwnerID: owner, ProjectID: "visual-project", AssetID: "linked"}},
		{Table: "asset_reference_sets", RowSHA256: "5", ReferenceSet: &coreoriginals.ReferenceSetSnapshot{ID: "visual-set", OwnerID: owner, ServiceID: "visual"}},
		{Table: "asset_reference_sets", RowSHA256: "6", ReferenceSet: &coreoriginals.ReferenceSetSnapshot{ID: "video-set", OwnerID: owner, ServiceID: "video"}},
		{Table: "asset_reference_pins", RowSHA256: "7", ReferencePin: &coreoriginals.ReferencePinSnapshot{ReferenceSetID: "visual-set", OwnerID: owner, AssetID: "pinned"}},
		{Table: "asset_reference_pins", RowSHA256: "8", ReferencePin: &coreoriginals.ReferencePinSnapshot{ReferenceSetID: "video-set", OwnerID: owner, AssetID: "video-only"}},
	}
	selected, err := selectOrganization(owner, projects, originals, []string{"base"}, facts)
	if err != nil {
		t.Fatal(err)
	}
	if len(selected.AssetIDs) != 3 || len(selected.Facts) != 5 {
		t.Fatal("owned organization not closed", len(selected.AssetIDs), len(selected.Facts))
	}
	for _, id := range selected.AssetIDs {
		if id == "video-only" {
			t.Fatal("another service's pin granted to Visual")
		}
	}
	for _, d := range selected.Facts {
		if d.Folder != nil && d.Folder.ID == "unselected-library" {
			t.Fatal("whole mutable global library duplicated")
		}
	}
	facts = append(facts, coreoriginals.OrganizationSnapshot{Table: "asset_visual_project_links", RowSHA256: "9", VisualLink: &coreoriginals.VisualLinkSnapshot{ID: "bad-link", OwnerID: owner, ProjectID: "another-project", AssetID: "base"}})
	if _, err = selectOrganization(owner, projects, originals, []string{"base"}, facts); err == nil {
		t.Fatal("cross-account project link accepted")
	}
}
