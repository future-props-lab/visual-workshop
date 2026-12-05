package migration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"reflect"
	"sort"
)

// SourceBusinessReferenceProof attests only the known Visual DB selector
// contract. All IDs remain private in the digest; no second account/resource
// fact store is created. External bundle requirements are deliberately explicit.
type SourceBusinessReferenceProof struct {
	Version                 int              `json:"version"`
	Scope                   string           `json:"scope"`
	Complete                bool             `json:"complete"`
	Owners                  int              `json:"owners"`
	References              int64            `json:"references"`
	ArchivedReferences      int64            `json:"archived_references"`
	ArchivedDecisionHistory int64            `json:"archived_decision_history"`
	SHA256                  string           `json:"sha256"`
	PolicySHA256            string           `json:"policy_sha256"`
	ArchivedTables          map[string]int64 `json:"archived_tables"`
	ExternalRequirements    []string         `json:"external_requirements"`
}

func sourceReferenceProof(ctx context.Context, r SourceBusinessRequest) (SourceBusinessReferenceProof, error) {
	out := SourceBusinessReferenceProof{Version: 1, Scope: "known_visual_business_database", ArchivedTables: map[string]int64{}, ExternalRequirements: []string{"identity_owner_validation", "global_assets_originals_and_placement", "models_prepared_plan_history", "rendering_history", "project_copy_and_other_sidefiles", "account_projection_and_publication"}}
	db, e := openCheckedDB(ctx, filepath.Join(r.StageRoot, "source.db"), true)
	if e != nil {
		return out, e
	}
	known, e := checkLegacyStructure(ctx, db)
	if e != nil {
		db.Close()
		return out, e
	}
	if e = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM visual_generation_decisions d LEFT JOIN visual_workshop_projects p ON p.id=d.project_id WHERE p.id IS NULL`).Scan(&out.ArchivedDecisionHistory); e != nil {
		db.Close()
		return out, ErrSourceBusiness
	}
	tables := []string{}
	for table := range known {
		tables = append(tables, table)
	}
	sort.Strings(tables)
	owners := map[string]bool{}
	for _, table := range tables {
		cols, e := columnNames(ctx, db, table)
		if e != nil {
			db.Close()
			return out, e
		}
		if !cols["owner_user_id"] {
			continue
		}
		rows, e := db.QueryContext(ctx, "SELECT DISTINCT owner_user_id FROM "+quote(table)+" ORDER BY owner_user_id")
		if e != nil {
			db.Close()
			return out, ErrSourceBusiness
		}
		for rows.Next() {
			var owner string
			if rows.Scan(&owner) != nil || owner == "" || len(owner) > 128 {
				rows.Close()
				db.Close()
				return out, ErrSourceBusiness
			}
			owners[owner] = true
			if len(owners) > 10000 {
				rows.Close()
				db.Close()
				return out, ErrSourceBusiness
			}
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			db.Close()
			return out, ErrSourceBusiness
		}
	}
	db.Close()
	keys := []string{}
	for key := range owners {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	hash := sha256.New()
	encoder := json.NewEncoder(hash)
	for _, owner := range keys {
		coverage, e := selectSourceBusiness(ctx, r, owner, func(value BusinessSelector) error {
			if value.AssetID != "" {
				out.References++
				if value.Archived {
					out.ArchivedReferences++
				}
			}
			return encoder.Encode(value)
		})
		if e != nil || !coverage.ReferenceComplete {
			return out, ErrSourceBusiness
		}
		out.ArchivedTables = coverage.ArchiveTables
	}
	// Empty DB still requires exhaustive schema classification, not vacuous success.
	if len(keys) == 0 {
		coverage, e := selectSourceBusiness(ctx, r, "no-account", func(BusinessSelector) error { return ErrSourceBusiness })
		if e != nil || !coverage.ReferenceComplete {
			return out, ErrSourceBusiness
		}
		out.ArchivedTables = coverage.ArchiveTables
	}
	rules, _ := json.Marshal(sourceJSONRules)
	policy := sha256.Sum256(append([]byte("visual-source-db-reference-v2:deleted-project-decisions-are-inert-history\n"+SourceBusinessRevision+"\n"), rules...))
	out.PolicySHA256 = hex.EncodeToString(policy[:])
	out.SHA256 = hex.EncodeToString(hash.Sum(nil))
	out.Owners = len(keys)
	out.Complete = true
	return out, nil
}
func sameSourceProof(a, b *SourceBusinessReferenceProof) bool {
	return a != nil && b != nil && reflect.DeepEqual(a, b)
}
