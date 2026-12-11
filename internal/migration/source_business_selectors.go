package migration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"path/filepath"
	"sort"
	"strings"
)

// BusinessSelector is PRIVATE retention evidence, never read/execution authority.
// Archived means the declared original project is no longer in current projects;
// its history is retained without inventing a current project or account grant.
// Every emitted callback is provisional until the entire selection succeeds.
type BusinessSelector struct {
	OwnerID, ProjectID, AssetID, Table, Field string
	Archived                                  bool
}
type BusinessSelectionCoverage struct {
	ReferenceComplete bool             `json:"reference_complete"`
	Scope             string           `json:"scope"`
	Covered           []string         `json:"covered"`
	Uncovered         []string         `json:"uncovered"`
	ArchivedFields    []string         `json:"archived_fields"`
	UnknownTables     []string         `json:"unknown_tables"`
	ArchiveTables     map[string]int64 `json:"archive_tables"`
}

// SelectSourceBusiness closes the known Source Visual DB asset slots. It does
// not claim global Assets, Models prepared plans, project-copy ZIPs, Rendering,
// or other sidefiles complete. Unknown tables remain whole-database archives and
// emit no per-account rows. No status/hidden/final filter discards old versions.
func SelectSourceBusiness(ctx context.Context, r SourceBusinessRequest, ownerID string, yield func(BusinessSelector) error) (BusinessSelectionCoverage, error) {
	if _, e := VerifySourceBusiness(ctx, r); e != nil {
		return BusinessSelectionCoverage{}, e
	}
	return selectSourceBusiness(ctx, r, ownerID, yield)
}
func selectSourceBusiness(ctx context.Context, r SourceBusinessRequest, ownerID string, yield func(BusinessSelector) error) (_ BusinessSelectionCoverage, resultErr error) {
	phase := "selector_source_binding"
	defer func() {
		var existing *SourceBusinessFailure
		if resultErr != nil && !errors.As(resultErr, &existing) {
			resultErr = &SourceBusinessFailure{phase, resultErr}
		}
	}()
	coverage := BusinessSelectionCoverage{Scope: "known_visual_business_database", ArchiveTables: map[string]int64{}}
	if ownerID == "" || len(ownerID) > 128 || yield == nil {
		return coverage, ErrSourceBusiness
	}
	path := filepath.Join(r.StageRoot, "source.db")
	held, e := openSource(FileEvidence{path, r.Database.Bytes, r.Database.SHA256}, true)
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
	scopes, e := readSourceScopes(ctx, db)
	if e != nil {
		return coverage, e
	}
	emit := func(pid, asset, table, field string) error {
		if pid != "" {
			if actual, ok := scopes.projects[pid]; ok && actual != ownerID {
				return ErrSourceBusiness
			}
		}
		return yield(BusinessSelector{OwnerID: ownerID, ProjectID: pid, AssetID: asset, Table: table, Field: field, Archived: pid != "" && scopes.projects[pid] == ""})
	}
	pids := []string{}
	for id, owner := range scopes.projects {
		if owner == ownerID {
			pids = append(pids, id)
		}
	}
	sort.Strings(pids)
	for _, id := range pids {
		if e = emit(id, "", "visual_workshop_projects", "id"); e != nil {
			return coverage, e
		}
	}
	coverage.Covered = append(coverage.Covered, "visual_workshop_projects.id")
	names, e := sourceTables(ctx, db)
	if e != nil {
		return coverage, e
	}
	for _, table := range names {
		if !known[table] {
			var n int64
			if db.QueryRowContext(ctx, "SELECT count(*) FROM "+quote(table)).Scan(&n) != nil {
				return coverage, ErrSourceBusiness
			}
			coverage.UnknownTables = append(coverage.UnknownTables, table)
			coverage.ArchiveTables[table] = n
			continue
		}
		fields, e := sourceJSONColumns(ctx, db, table)
		if e != nil {
			return coverage, e
		}
		for _, field := range fields {
			rule, ok := sourceJSONRules[table][field]
			if !ok {
				coverage.Uncovered = append(coverage.Uncovered, table+"."+field)
				continue
			}
			phase = "selector_" + table + "." + field
			coverage.Covered = append(coverage.Covered, table+"."+field)
			if rule == "archive" {
				coverage.ArchivedFields = append(coverage.ArchivedFields, table+"."+field)
			}
			query, scopeKind, e := sourceSelect(ctx, db, table, field)
			if e != nil {
				return coverage, e
			}
			// Check length first; no SQL driver allocates a huge JSON cell before our
			// fixed bound. Values over the bound block rather than truncate/skip.
			var oversized int
			if db.QueryRowContext(ctx, "SELECT count(*) FROM ("+query+") WHERE length(CAST(value AS BLOB))>?", ownerID, 16<<20).Scan(&oversized) != nil || oversized != 0 {
				return coverage, ErrSourceBusiness
			}
			rows, e := db.QueryContext(ctx, query, ownerID)
			if e != nil {
				return coverage, ErrSourceBusiness
			}
			for rows.Next() {
				var scope string
				var raw []byte
				if rows.Scan(&scope, &raw) != nil {
					rows.Close()
					return coverage, ErrSourceBusiness
				}
				if table == "project_operation_receipts" && field == "result" {
					raw, e = operations.DecodeResult(raw)
					if e != nil || len(raw) > 16<<20 {
						rows.Close()
						return coverage, ErrSourceBusiness
					}
				}
				pid, e := scopes.project(scopeKind, scope, ownerID)
				if e != nil {
					rows.Close()
					return coverage, e
				}
				if table == "project_operation_receipts" && operations.IsSessionResult(raw) {
					continue
				}
				value, e := parseSourceValue(rule, raw)
				if e != nil {
					rows.Close()
					return coverage, e
				}
				if value.scopeProject != "" {
					if pid != "" && pid != value.scopeProject {
						rows.Close()
						return coverage, ErrSourceBusiness
					}
					pid = value.scopeProject
				}
				if _, e = scopes.project("project", pid, ownerID); e != nil {
					rows.Close()
					return coverage, e
				}
				if e = scopes.checkRelations(value.relations, ownerID, pid); e != nil {
					rows.Close()
					return coverage, e
				}
				for _, ref := range value.refs {
					p := pid
					if ref.ProjectID != "" {
						p = ref.ProjectID
					}
					if e = emit(p, ref.AssetID, table, field); e != nil {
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
		}
	}
	// Typed IDs are explicitly enumerated, including provider observations whose
	// publication acknowledgement was lost. They never enter an execution queue.
	for _, entry := range [][2]string{{"visual_node_outputs", "asset_id"}, {"visual_node_outputs", "inspection_asset_id"}, {"visual_generation_tasks", "result_asset_id"}, {"visual_generation_batches", "result_asset_id"}, {"visual_acceptance_asset_references", "asset_id"}, {"visual_card_cleanup_files", "asset_id"}, {"visual_generation_dispatches", "pending_asset_id"}, {"visual_composition_dispatches", "pending_asset_id"}} {
		phase = "selector_" + entry[0] + "." + entry[1]
		coverage.Covered = append(coverage.Covered, entry[0]+"."+entry[1])
		query, kind, e := sourceSelect(ctx, db, entry[0], entry[1])
		if e != nil {
			return coverage, e
		}
		rows, e := db.QueryContext(ctx, query, ownerID)
		if e != nil {
			return coverage, ErrSourceBusiness
		}
		for rows.Next() {
			var scope string
			var asset sql.NullString
			if rows.Scan(&scope, &asset) != nil {
				rows.Close()
				return coverage, ErrSourceBusiness
			}
			pid, e := scopes.project(kind, scope, ownerID)
			if e != nil {
				rows.Close()
				return coverage, e
			}
			if asset.Valid && asset.String != "" {
				if !safeID(asset.String) {
					rows.Close()
					return coverage, ErrSourceBusiness
				}
				if e = emit(pid, asset.String, entry[0], entry[1]); e != nil {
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
	}
	phase = "selector_owned_links"
	if e = checkSourceLinks(ctx, db, scopes, ownerID); e != nil {
		return coverage, e
	}
	coverage.Covered = append(coverage.Covered, "visual_project_settings.card_id (owned card relation)", "visual_generation_decisions (Models plan digest; no local assets)", "visual_project_copies (source project / snapshot batch relation)")
	sort.Strings(coverage.Covered)
	sort.Strings(coverage.Uncovered)
	sort.Strings(coverage.ArchivedFields)
	if e = held.check(); e != nil {
		return coverage, e
	}
	coverage.ReferenceComplete = len(coverage.Uncovered) == 0
	return coverage, nil
}
func sourceTables(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, e := db.QueryContext(ctx, `SELECT name FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name!='_fpl_service_schema' ORDER BY name`)
	if e != nil {
		return nil, ErrSourceBusiness
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if rows.Scan(&s) != nil {
			return nil, ErrSourceBusiness
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
func sourceJSONColumns(ctx context.Context, db *sql.DB, table string) ([]string, error) {
	rows, e := db.QueryContext(ctx, "PRAGMA table_info("+quote(table)+")")
	if e != nil {
		return nil, ErrSourceBusiness
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var cid, nn, pk int
		var col, kind string
		var def any
		if rows.Scan(&cid, &col, &kind, &nn, &def, &pk) != nil {
			return nil, ErrSourceBusiness
		}
		if kind == "JSON" {
			out = append(out, col)
		}
	}
	sort.Strings(out)
	return out, rows.Err()
}
func sourceSelect(ctx context.Context, db *sql.DB, table, field string) (string, string, error) {
	cols, e := columnNames(ctx, db, table)
	if e != nil {
		return "", "", e
	}
	scope := "''"
	kind := "project"
	where := "c.owner_user_id=?"
	join := ""
	if cols["project_id"] {
		scope = "COALESCE(c.project_id,'')"
	}
	if !cols["owner_user_id"] {
		if !cols["project_id"] {
			return "", "", ErrSourceBusiness
		}
		join = " JOIN visual_workshop_projects p ON p.id=c.project_id"
		where = "p.owner_user_id=?"
	}
	switch table {
	case "project_operation_receipts":
		scope = "c.resource_id"
		kind = "operation"
	case "visual_generation_dispatches":
		scope = "c.task_id"
		kind = "task"
	case "visual_composition_dispatches":
		scope = "c.batch_id"
		kind = "batch"
	case "visual_review_dispatches":
		scope = "c.run_id"
		kind = "run"
	}
	return fmt.Sprintf("SELECT %s AS scope,c.%s AS value FROM %s c%s WHERE %s ORDER BY c.rowid", scope, quote(field), quote(table), join, where), kind, nil
}

type sourceScoped struct{ owner, project string }
type sourceScopes struct {
	projects                                     map[string]string
	cards, tasks, batches, outputs, scenes, runs map[string]sourceScoped
}

func readSourceScopes(ctx context.Context, db *sql.DB) (sourceScopes, error) {
	out := sourceScopes{projects: map[string]string{}, cards: map[string]sourceScoped{}, tasks: map[string]sourceScoped{}, batches: map[string]sourceScoped{}, outputs: map[string]sourceScoped{}, scenes: map[string]sourceScoped{}, runs: map[string]sourceScoped{}}
	rows, e := db.QueryContext(ctx, "SELECT id,owner_user_id FROM visual_workshop_projects")
	if e != nil {
		return out, ErrSourceBusiness
	}
	for rows.Next() {
		var id, owner string
		if rows.Scan(&id, &owner) != nil {
			rows.Close()
			return out, ErrSourceBusiness
		}
		out.projects[id] = owner
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, ErrSourceBusiness
	}
	for _, entry := range []struct {
		table string
		dest  map[string]sourceScoped
		own   bool
	}{{"visual_asset_cards", out.cards, true}, {"visual_generation_tasks", out.tasks, true}, {"visual_generation_batches", out.batches, true}, {"visual_node_outputs", out.outputs, false}, {"visual_previs_scenes", out.scenes, false}, {"visual_acceptance_runs", out.runs, true}} {
		owner := "p.owner_user_id"
		join := " JOIN visual_workshop_projects p ON p.id=c.project_id"
		if entry.own {
			owner = "c.owner_user_id"
			join = ""
		}
		rows, e = db.QueryContext(ctx, "SELECT c.id,"+owner+",COALESCE(c.project_id,'') FROM "+quote(entry.table)+" c"+join)
		if e != nil {
			return out, ErrSourceBusiness
		}
		for rows.Next() {
			var id string
			var s sourceScoped
			if rows.Scan(&id, &s.owner, &s.project) != nil {
				rows.Close()
				return out, ErrSourceBusiness
			}
			entry.dest[id] = s
			if len(out.cards)+len(out.tasks)+len(out.batches)+len(out.outputs)+len(out.scenes)+len(out.runs) > 100_000 {
				rows.Close()
				return out, ErrSourceBusiness
			}
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return out, ErrSourceBusiness
		}
	}
	return out, nil
}
func (s sourceScopes) project(kind, key, owner string) (string, error) {
	if kind == "operation" {
		for _, prefix := range []string{"previs-upload:", "card-generation:"} {
			key = strings.TrimPrefix(key, prefix)
		}
	}
	switch kind {
	case "task", "batch", "run":
		m := s.tasks
		if kind == "batch" {
			m = s.batches
		} else if kind == "run" {
			m = s.runs
		}
		value, ok := m[key]
		if !ok || value.owner != owner {
			return "", ErrSourceBusiness
		}
		return value.project, nil
	}
	if actual, ok := s.projects[key]; ok && actual != owner {
		return "", ErrSourceBusiness
	}
	return key, nil
}
func (s sourceScopes) checkRelations(r sourceRelations, owner, pid string) error {
	for _, actual := range r.Owners {
		if actual != owner {
			return ErrSourceBusiness
		}
	}
	for _, project := range r.Projects {
		if actual, ok := s.projects[project]; ok && actual != owner {
			return ErrSourceBusiness
		}
	}
	for _, entry := range []struct {
		ids     []string
		values  map[string]sourceScoped
		project bool
	}{{r.Cards, s.cards, false}, {r.Tasks, s.tasks, true}, {r.Outputs, s.outputs, true}, {r.Scenes, s.scenes, true}} {
		for _, id := range entry.ids {
			if value, ok := entry.values[id]; ok && (value.owner != owner || entry.project && pid != "" && value.project != pid) {
				return ErrSourceBusiness
			}
		}
	}
	return nil
}
func checkSourceLinks(ctx context.Context, db *sql.DB, s sourceScopes, owner string) error {
	rows, e := db.QueryContext(ctx, `SELECT c.project_id,c.card_id FROM visual_project_settings c JOIN visual_workshop_projects p ON p.id=c.project_id WHERE p.owner_user_id=? AND c.card_id IS NOT NULL`, owner)
	if e != nil {
		return ErrSourceBusiness
	}
	for rows.Next() {
		var pid, id string
		if rows.Scan(&pid, &id) != nil {
			rows.Close()
			return ErrSourceBusiness
		}
		if e = s.checkRelations(sourceRelations{Cards: []string{id}}, owner, pid); e != nil {
			rows.Close()
			return e
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return ErrSourceBusiness
	}
	var invalid int
	// Dispatches must not borrow another account/project's decision or task.
	if db.QueryRowContext(ctx, `SELECT count(*) FROM visual_generation_dispatches d JOIN visual_generation_tasks t ON t.id=d.task_id JOIN visual_generation_decisions p ON p.id=d.plan_id WHERE d.owner_user_id=? AND (d.owner_user_id<>t.owner_user_id OR d.owner_user_id<>p.owner_user_id OR t.project_id<>p.project_id)`, owner).Scan(&invalid) != nil || invalid != 0 {
		return ErrSourceBusiness
	}
	rows, e = db.QueryContext(ctx, `SELECT source_project_id FROM visual_project_copies WHERE owner_user_id=?`, owner)
	if e != nil {
		return ErrSourceBusiness
	}
	for rows.Next() {
		var pid string
		if rows.Scan(&pid) != nil {
			rows.Close()
			return ErrSourceBusiness
		}
		if actual, ok := s.projects[pid]; ok && actual != owner {
			rows.Close()
			return ErrSourceBusiness
		}
	}
	e = rows.Err()
	rows.Close()
	return e
}
