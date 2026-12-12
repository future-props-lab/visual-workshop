// Package schema owns this application's frozen historical service schemas.
package schema

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	sharedassets "github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectcertification"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

//go:embed legacy.json
var legacy []byte

// Registries returns independent values, preventing callers from changing startup checks.
func Registries() map[string][]sqlite.Migration {
	var result map[string][]sqlite.Migration
	if err := json.Unmarshal(legacy, &result); err != nil {
		panic(err)
	}
	// The shared implementation owns subsequent Assets migrations; the historical prefix is immutable.
	shared := sharedassets.Migrations()
	for position, migration := range result["assets"] {
		if position >= len(shared) || migration.ID != shared[position].ID || migration.Checksum() != shared[position].Checksum() {
			panic("shared Assets historical schema differs from application baseline")
		}
	}
	result["assets"] = shared
	result["visual"] = append(result["visual"], generationUploadMigrations()...)
	result["visual"] = append(result["visual"], generationIntakeMigrations()...)
	result["visual"] = append(result["visual"], projectRemovalMigrations()...)
	result["visual"] = append(result["visual"], sqlite.Migration{
		ID: "0031_go_project_certification", SQL: projectcertification.Schema,
	})
	return result
}
func Open(ctx context.Context, root, service string) (*sql.DB, error) {
	registry, ok := Registries()[service]
	if !ok {
		return nil, fmt.Errorf("服务数据库不归本应用管理")
	}
	if _, err := privatefile.CheckRoot(root); err != nil {
		return nil, err
	}
	db, err := sqlite.Open(ctx, filepath.Join(root, service, "service.db"), false)
	if err != nil {
		return nil, err
	}
	if err := sqlite.Check(ctx, db, service, registry); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Initialize is reserved for an explicit CLI operation in a new staging directory.
func Initialize(ctx context.Context, root string) error {
	if _, err := privatefile.CheckRoot(root); err != nil {
		return err
	}
	registries := Registries()
	names := make([]string, 0, len(registries))
	for name := range registries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
		db, err := sqlite.Create(ctx, filepath.Join(dir, "service.db"))
		if err != nil {
			return err
		}
		err = sqlite.Apply(ctx, db, name, registries[name])
		closeErr := db.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
