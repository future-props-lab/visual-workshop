package migration

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"reflect"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/schema"
)

func openCheckedDB(ctx context.Context, path string, readonly bool) (*sql.DB, error) {
	if noLinks(path) != nil || noJournal(path) != nil {
		return nil, ErrSourceBusiness
	}
	u := url.URL{Scheme: "file", Path: path}
	q := u.Query()
	q.Set("mode", "rw")
	q.Add("_pragma", "foreign_keys(1)")
	q.Set("_txlock", "immediate")
	if readonly {
		q.Set("mode", "ro")
		q.Set("immutable", "1")
		q.Add("_pragma", "query_only(1)")
	}
	u.RawQuery = q.Encode()
	db, e := sql.Open("sqlite", u.String())
	if e != nil {
		return nil, ErrSourceBusiness
	}
	db.SetMaxOpenConns(1)
	if db.PingContext(ctx) != nil {
		db.Close()
		return nil, ErrSourceBusiness
	}
	return db, nil
}
func quote(v string) string { return `"` + strings.ReplaceAll(v, `"`, `""`) + `"` }
func checkBusiness(ctx context.Context, db *sql.DB) (map[string]int64, error) {
	known, err := checkLegacyStructure(ctx, db)
	if err != nil {
		return nil, err
	}
	var integrity string
	if db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity) != nil || integrity != "ok" {
		return nil, ErrSourceBusiness
	}
	rows, e := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if e != nil {
		return nil, ErrSourceBusiness
	}
	bad := rows.Next()
	e = rows.Err()
	rows.Close()
	if bad || e != nil {
		return nil, ErrSourceBusiness
	}
	rows, e = db.QueryContext(ctx, `SELECT name FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name!='_fpl_service_schema' ORDER BY name`)
	if e != nil {
		return nil, ErrSourceBusiness
	}
	names := []string{}
	for rows.Next() {
		var name string
		if rows.Scan(&name) != nil {
			rows.Close()
			return nil, ErrSourceBusiness
		}
		names = append(names, name)
		if len(names) > 1024 {
			rows.Close()
			return nil, ErrSourceBusiness
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, ErrSourceBusiness
	}
	out := map[string]int64{}
	for _, name := range names {
		var n int64
		if db.QueryRowContext(ctx, "SELECT count(*) FROM "+quote(name)).Scan(&n) != nil {
			return nil, ErrSourceBusiness
		}
		out[name] = n
		// Provider-owned project tables carrying an explicit account must agree with
		// the owning project. Do not infer an owner for arbitrary unknown tables.
		cols, e := columnNames(ctx, db, name)
		if e != nil {
			return nil, e
		}
		if known[name] && cols["owner_user_id"] && cols["project_id"] {
			query := fmt.Sprintf(`SELECT count(*) FROM %s c LEFT JOIN visual_workshop_projects p ON p.id=c.project_id WHERE c.project_id IS NOT NULL AND (p.id IS NULL OR c.owner_user_id IS NULL OR c.owner_user_id<>p.owner_user_id)`, quote(name))
			if name == "visual_generation_decisions" {
				// Source deliberately keeps non-FK decision evidence after project
				// deletion. Preserve it as history, never as a new live project/job.
				// Existing projects still require the original matching owner.
				query = `SELECT count(*) FROM visual_generation_decisions c LEFT JOIN visual_workshop_projects p ON p.id=c.project_id WHERE c.owner_user_id IS NULL OR c.owner_user_id='' OR (p.id IS NOT NULL AND c.owner_user_id<>p.owner_user_id)`
			}
			if db.QueryRowContext(ctx, query).Scan(&n) != nil || n != 0 {
				return nil, ErrSourceBusiness
			}
		}
	}
	return out, nil
}
func columnNames(ctx context.Context, db *sql.DB, table string) (map[string]bool, error) {
	rows, e := db.QueryContext(ctx, "PRAGMA table_info("+quote(table)+")")
	if e != nil {
		return nil, ErrSourceBusiness
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var cid, notnull, pk int
		var name, kind string
		var def any
		if rows.Scan(&cid, &name, &kind, &notnull, &def, &pk) != nil {
			return nil, ErrSourceBusiness
		}
		out[name] = true
	}
	return out, rows.Err()
}

// Compare every original table/column against the actual immutable provider
// registry. Ledger alone cannot attest a dropped/renamed/altered table. Extra
// tables remain preserved, but never gain selector or execution semantics.
func checkLegacyStructure(ctx context.Context, db *sql.DB) (map[string]bool, error) {
	baseline, e := sql.Open("sqlite", ":memory:")
	if e != nil {
		return nil, ErrSourceBusiness
	}
	defer baseline.Close()
	baseline.SetMaxOpenConns(1)
	if sqlite.Apply(ctx, baseline, "visual", schema.Registries()["visual"][:sourceLedgerLength]) != nil {
		return nil, ErrSourceBusiness
	}
	rows, e := baseline.QueryContext(ctx, `SELECT name FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name!='_fpl_service_schema'`)
	if e != nil {
		return nil, ErrSourceBusiness
	}
	names := []string{}
	for rows.Next() {
		var name string
		if rows.Scan(&name) != nil {
			rows.Close()
			return nil, ErrSourceBusiness
		}
		names = append(names, name)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, ErrSourceBusiness
	}
	known := map[string]bool{}
	for _, name := range names {
		known[name] = true
		for _, pragma := range []string{"table_info", "foreign_key_list"} {
			want, e := pragmaSignature(ctx, baseline, pragma, name)
			if e != nil {
				return nil, e
			}
			got, e := pragmaSignature(ctx, db, pragma, name)
			if e != nil || !reflect.DeepEqual(want, got) {
				return nil, ErrSourceBusiness
			}
		}
	}
	return known, nil
}
func pragmaSignature(ctx context.Context, db *sql.DB, pragma, table string) ([][]any, error) {
	rows, e := db.QueryContext(ctx, "PRAGMA "+pragma+"("+quote(table)+")")
	if e != nil {
		return nil, ErrSourceBusiness
	}
	defer rows.Close()
	cols, e := rows.Columns()
	if e != nil {
		return nil, ErrSourceBusiness
	}
	out := [][]any{}
	for rows.Next() {
		values := make([]any, len(cols))
		ptr := make([]any, len(cols))
		for i := range values {
			ptr[i] = &values[i]
		}
		if rows.Scan(ptr...) != nil {
			return nil, ErrSourceBusiness
		}
		out = append(out, values)
	}
	return out, rows.Err()
}
