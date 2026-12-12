package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

// Metadata and receipts are all-or-nothing. A concurrent winner owns its own
// leases. A failed COMMIT leaves our originals in place for reconciliation.
type assetCopyBatch struct {
	files     []stagedAssetCopy
	published bool
	uncertain bool
}

func (b *assetCopyBatch) publish(ctx context.Context, db *sql.DB, op assetCopyOperation, fresh func(context.Context) error) ([]assetCopyReceipt, error) {
	var prior []assetCopyReceipt
	err := sqlite.Transaction(ctx, db, func(tx *sql.Tx) error {
		if err := op.checkPlacement(ctx, tx); err != nil {
			return err
		}
		var err error
		prior, err = op.lookup(ctx, tx)
		if err != nil || prior != nil {
			return err
		}
		for _, item := range b.files {
			current, err := ownedAssetRow(ctx, tx, op.owner, item.source.ID)
			if err != nil {
				return err
			}
			if current != item.source {
				return assetCopyConflict()
			}
			if err = insertOwnedAsset(ctx, tx, item.target, assetCopyConflict); err != nil {
				return err
			}
		}
		if err = op.record(ctx, tx, b.files); err != nil {
			return err
		}
		return fresh(ctx)
	})
	var lost *sqlite.CommitError
	b.uncertain = errors.As(err, &lost)
	b.published = err == nil && prior == nil
	return prior, err
}

func (b *assetCopyBatch) finish(ctx context.Context) error {
	clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	var problem error
	for _, item := range b.files {
		switch {
		case b.published:
			problem = errors.Join(problem, item.lease.Committed(clean))
		case !b.uncertain:
			problem = errors.Join(problem, item.lease.DiscardKnownRollback(clean))
		}
		problem = errors.Join(problem, item.lease.Close())
	}
	return problem
}
