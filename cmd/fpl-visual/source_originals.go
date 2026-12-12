package main

import (
	"context"
	"database/sql"
	"path/filepath"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/sourceassets"
	"github.com/future-props-lab/visual-workshop/internal/storage"
)

const sourceOriginalMaxBytes int64 = 64 << 30

// Import assembly creates the private cache directory while stopped. Startup
// opens it only when this application's own Assets contains imported locators;
// it never creates missing storage, adopts source paths or grants activation.
func configureSourceOriginals(ctx context.Context, runtime apphost.Runtime, db *sql.DB, files *assets.Store) (*assets.Store, error) {
	var imported bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM visual_assets WHERE storage_version=?)`, assets.ImportedStorageVersion).Scan(&imported); err != nil {
		return nil, err
	}
	if !imported {
		return files, nil
	}
	resolver, err := sourceassets.New(sourceassets.Config{
		Bindings: storage.SourceOriginalBindings{DB: db}, Core: runtime.Core,
		CacheRoot: filepath.Join(runtime.Root, "source-original-cache"), MaxBytes: sourceOriginalMaxBytes,
		Subject: func(ctx context.Context) (sourceassets.Subject, error) {
			p, err := apphost.Current(ctx)
			if err != nil {
				return sourceassets.Subject{}, err
			}
			return sourceassets.Subject{AccountID: p.Account.ID, LegacyOwner: p.OwnerID,
				Application: "dsh-visual-workshop", UserSession: p.Token, Fresh: p.Refresh}, nil
		},
	})
	if err != nil {
		return nil, err
	}
	return files.WithImportedOriginals(resolver)
}
