package migration

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/future-props-lab/fpl-kit/entityedit"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

// BusinessSelector is PRIVATE migration evidence, never a read authorization.
// No status/is_final filter is applied: cancelled tasks, hidden/history outputs
// and inactive Canvas input versions must retain their original references.
// Callers must discard any partial stream on error and must NOT publish merely
// because this stream returned: ReferenceComplete is deliberately false.
type BusinessSelector struct{ OwnerID, ProjectID, AssetID, Table, Field string }
type BusinessSelectionCoverage struct {
	ReferenceComplete bool     `json:"reference_complete"`
	Covered           []string `json:"covered"`
	Uncovered         []string `json:"uncovered"`
	UnknownTables     []string `json:"unknown_tables"`
}

// SelectSourceBusiness reads only the preserved original, scoped by the explicit
// project owner. It never opens global Assets or follows file names/URLs. The
// initial selector intentionally covers only reviewed native Canvas semantics
// and typed asset columns; all other JSON fields are named as blockers.
func SelectSourceBusiness(ctx context.Context, r SourceBusinessRequest, ownerID string, yield func(BusinessSelector) error) (BusinessSelectionCoverage, error) {
	coverage := BusinessSelectionCoverage{Covered: []string{"visual_workshop_projects.id", "visual_canvas_documents.nodes (including inactive prompt versions)", "visual_node_outputs.asset_id", "visual_node_outputs.inspection_asset_id", "visual_generation_tasks.result_asset_id", "visual_generation_batches.result_asset_id", "visual_acceptance_asset_references.asset_id", "visual_card_cleanup_files.asset_id"}}
	if ownerID == "" || len(ownerID) > 128 || yield == nil {
		return coverage, ErrSourceBusiness
	}
	if _, e := VerifySourceBusiness(ctx, r); e != nil {
		return coverage, e
	}
	path := r.StageRoot + "/source.db"
	ev := FileEvidence{path, r.Database.Bytes, r.Database.SHA256}
	held, e := openSource(ev, true)
	if e != nil {
		return coverage, e
	}
	defer held.f.Close()
	db, e := openCheckedDB(ctx, path, true)
	if e != nil {
		return coverage, e
	}
	defer db.Close()
	known, e := checkLegacyStructure(ctx, db)
	if e != nil {
		return coverage, e
	}
	rows, e := db.QueryContext(ctx, `SELECT name FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name!='_fpl_service_schema' ORDER BY name`)
	if e != nil {
		return coverage, ErrSourceBusiness
	}
	names := []string{}
	for rows.Next() {
		var name string
		if rows.Scan(&name) != nil {
			rows.Close()
			return coverage, ErrSourceBusiness
		}
		names = append(names, name)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return coverage, ErrSourceBusiness
	}
	for _, name := range names {
		if !known[name] {
			coverage.UnknownTables = append(coverage.UnknownTables, name)
			continue
		}
		// Listing a JSON column as unreviewed does not interpret its contents or
		// assign rows to an owner. Only explicit selectors below emit references.
		rows, e = db.QueryContext(ctx, "PRAGMA table_info("+quote(name)+")")
		if e != nil {
			return coverage, ErrSourceBusiness
		}
		for rows.Next() {
			var cid, nn, pk int
			var col, kind string
			var def any
			if rows.Scan(&cid, &col, &kind, &nn, &def, &pk) != nil {
				rows.Close()
				return coverage, ErrSourceBusiness
			}
			if kind == "JSON" && !(name == "visual_canvas_documents" && col == "nodes") {
				coverage.Uncovered = append(coverage.Uncovered, name+"."+col)
			}
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return coverage, ErrSourceBusiness
		}
	}
	sort.Strings(coverage.Uncovered)
	rows, e = db.QueryContext(ctx, `SELECT id FROM visual_workshop_projects WHERE owner_user_id=? ORDER BY id`, ownerID)
	if e != nil {
		return coverage, ErrSourceBusiness
	}
	for rows.Next() {
		var id string
		if rows.Scan(&id) != nil {
			rows.Close()
			return coverage, ErrSourceBusiness
		}
		if e = yield(BusinessSelector{OwnerID: ownerID, ProjectID: id, Table: "visual_workshop_projects", Field: "id"}); e != nil {
			rows.Close()
			return coverage, e
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return coverage, ErrSourceBusiness
	}
	for _, entry := range [][2]string{{"visual_node_outputs", "asset_id"}, {"visual_node_outputs", "inspection_asset_id"}, {"visual_generation_tasks", "result_asset_id"}, {"visual_generation_batches", "result_asset_id"}, {"visual_acceptance_asset_references", "asset_id"}} {
		query := fmt.Sprintf(`SELECT c.project_id,c.%s FROM %s c JOIN visual_workshop_projects p ON p.id=c.project_id WHERE p.owner_user_id=? AND c.%s IS NOT NULL AND c.%s<>'' ORDER BY c.project_id,c.%s`, quote(entry[1]), quote(entry[0]), quote(entry[1]), quote(entry[1]), quote(entry[1]))
		rows, e = db.QueryContext(ctx, query, ownerID)
		if e != nil {
			return coverage, ErrSourceBusiness
		}
		for rows.Next() {
			var pid, aid string
			if rows.Scan(&pid, &aid) != nil {
				rows.Close()
				return coverage, ErrSourceBusiness
			}
			if e = yield(BusinessSelector{ownerID, pid, aid, entry[0], entry[1]}); e != nil {
				rows.Close()
				return coverage, e
			}
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return coverage, ErrSourceBusiness
		}
	}
	rows, e = db.QueryContext(ctx, `SELECT asset_id FROM visual_card_cleanup_files WHERE owner_user_id=? ORDER BY asset_id`, ownerID)
	if e != nil {
		return coverage, ErrSourceBusiness
	}
	for rows.Next() {
		var aid string
		if rows.Scan(&aid) != nil {
			rows.Close()
			return coverage, ErrSourceBusiness
		}
		if e = yield(BusinessSelector{OwnerID: ownerID, AssetID: aid, Table: "visual_card_cleanup_files", Field: "asset_id"}); e != nil {
			rows.Close()
			return coverage, e
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return coverage, ErrSourceBusiness
	}
	// Bound each selected JSON value BEFORE the driver allocates it. Oversize is
	// an explicit blocker, never truncation. The whole original DB remains held.
	var oversized int
	if db.QueryRowContext(ctx, `SELECT count(*) FROM visual_canvas_documents c JOIN visual_workshop_projects p ON p.id=c.project_id WHERE p.owner_user_id=? AND length(CAST(c.nodes AS BLOB))>?`, ownerID, 16<<20).Scan(&oversized) != nil || oversized != 0 {
		return coverage, ErrSourceBusiness
	}
	rows, e = db.QueryContext(ctx, `SELECT c.project_id,c.nodes FROM visual_canvas_documents c JOIN visual_workshop_projects p ON p.id=c.project_id WHERE p.owner_user_id=? ORDER BY c.project_id`, ownerID)
	if e != nil {
		return coverage, ErrSourceBusiness
	}
	for rows.Next() {
		var pid string
		var raw []byte
		if rows.Scan(&pid, &raw) != nil {
			rows.Close()
			return coverage, ErrSourceBusiness
		}
		var nodes []entityedit.Item
		if json.Unmarshal(raw, &nodes) != nil {
			rows.Close()
			return coverage, ErrSourceBusiness
		}
		refs, e := project.ExistingCanvasAssets(nodes)
		if e != nil {
			rows.Close()
			return coverage, ErrSourceBusiness
		}
		for _, id := range refs {
			if e = yield(BusinessSelector{ownerID, pid, id, "visual_canvas_documents", "nodes"}); e != nil {
				rows.Close()
				return coverage, e
			}
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return coverage, ErrSourceBusiness
	}
	if e = held.check(); e != nil {
		return coverage, e
	}
	return coverage, nil
}
