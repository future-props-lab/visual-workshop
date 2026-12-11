package migration

import (
	"sort"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	coreoriginals "github.com/future-props-lab/fpl-core/maintenance/originals"
)

type organizationSelection struct {
	Facts    []coreoriginals.OrganizationSnapshot
	AssetIDs []string
}

// Selection is a proposal only. SQL application still requires live, sealed
// Core inventory evidence and this provider's stopped installation binding.
func selectOrganization(owner string, projects map[string]string, originals map[string]assets.Asset, baseIDs []string, all []coreoriginals.OrganizationSnapshot) (organizationSelection, error) {
	result := organizationSelection{Facts: []coreoriginals.OrganizationSnapshot{}, AssetIDs: []string{}}
	folders := map[string]coreoriginals.OrganizationSnapshot{}
	sets := map[string]bool{}
	selectedFolders := map[string]bool{}
	need := map[string]bool{}
	for _, id := range baseIDs {
		need[id] = true
	}
	for _, d := range all {
		if f := d.Folder; f != nil {
			if f.OwnerID != owner {
				return result, ErrSourceBusiness
			}
			folders[f.ID] = d
			if f.ProjectID.Valid && projects[f.ProjectID.String] == owner {
				selectedFolders[f.ID] = true
			}
		}
		if s := d.ReferenceSet; s != nil && s.ServiceID == "visual" {
			if s.OwnerID != owner {
				return result, ErrSourceBusiness
			}
			if s.ScopeProjectID.Valid && projects[s.ScopeProjectID.String] != "" && projects[s.ScopeProjectID.String] != owner {
				return result, ErrSourceBusiness
			}
			sets[s.ID] = true
			result.Facts = append(result.Facts, d)
		}
	}
	for _, d := range all {
		if link := d.VisualLink; link != nil {
			if link.OwnerID != owner {
				return result, ErrSourceBusiness
			}
			if actual := projects[link.ProjectID]; actual != "" && actual != owner {
				return result, ErrSourceBusiness
			}
			if projects[link.ProjectID] == owner {
				result.Facts = append(result.Facts, d)
				need[link.AssetID] = true
				if link.FolderID.Valid {
					selectedFolders[link.FolderID.String] = true
				}
			}
		}
		if pin := d.ReferencePin; pin != nil && sets[pin.ReferenceSetID] {
			if pin.OwnerID != owner {
				return result, ErrSourceBusiness
			}
			need[pin.AssetID] = true
			result.Facts = append(result.Facts, d)
		}
	}
	for id := range need {
		a, ok := originals[id]
		if !ok || a.OwnerID != owner {
			return result, ErrSourceBusiness
		}
		if a.ProjectID.Valid && projects[a.ProjectID.String] != "" && projects[a.ProjectID.String] != owner {
			return result, ErrSourceBusiness
		}
		if a.FolderID.Valid {
			f, ok := folders[a.FolderID.String]
			if !ok {
				return result, ErrSourceBusiness
			}
			if !f.Folder.ProjectID.Valid || projects[f.Folder.ProjectID.String] == owner {
				selectedFolders[a.FolderID.String] = true
			}
		}
		result.AssetIDs = append(result.AssetIDs, id)
	}
	visiting := map[string]bool{}
	included := map[string]bool{}
	var include func(string) error
	include = func(id string) error {
		if included[id] {
			return nil
		}
		if visiting[id] {
			return ErrSourceBusiness
		}
		f, ok := folders[id]
		if !ok {
			return ErrSourceBusiness
		}
		if f.Folder.ProjectID.Valid && projects[f.Folder.ProjectID.String] != owner {
			return ErrSourceBusiness
		}
		visiting[id] = true
		if f.Folder.ParentID.Valid {
			if err := include(f.Folder.ParentID.String); err != nil {
				return err
			}
		}
		visiting[id] = false
		included[id] = true
		result.Facts = append(result.Facts, f)
		return nil
	}
	for id := range selectedFolders {
		if err := include(id); err != nil {
			return result, err
		}
	}
	sort.Strings(result.AssetIDs)
	sort.Slice(result.Facts, func(i, j int) bool {
		a, b := result.Facts[i], result.Facts[j]
		if a.Table != b.Table {
			return a.Table < b.Table
		}
		return a.RowSHA256 < b.RowSHA256
	})
	return result, nil
}
