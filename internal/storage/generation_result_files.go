package storage

import (
	"bytes"
	"context"
	"database/sql"
	"errors"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/generationresult"
)

// GenerationResultFileStore only owns its namespace inside this application's
// existing Go receipt table. It changes neither Source SQL nor ordinary upload
// identifiers/results, and never discovers a sibling provider's database.
type GenerationResultFileStore struct{ db *sql.DB }

func NewGenerationResultFiles(ctx context.Context, db *sql.DB) (*GenerationResultFileStore, error) {
	if db == nil {
		return nil, generationresult.Pending()
	}
	if err := assets.Check(ctx, db); err != nil {
		return nil, err
	}
	return &GenerationResultFileStore{db: db}, nil
}
func resultConflict() error {
	return fault.New(409, "generation_result_conflict", "生成原件回执与原任务或资产不匹配")
}
func resultWriteOne(ctx context.Context, tx *sql.Tx, statement string, args ...any) error {
	r, err := tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return resultConflict()
	}
	return nil
}
func resultProjectWritable(ctx context.Context, q query, r generationresult.Request) error {
	var id string
	var deleted bool
	err := q.QueryRowContext(ctx, `SELECT id,deleted FROM asset_reference_sets WHERE owner_user_id=? AND service_id='visual' AND resource_kind='canvas' AND resource_id=?`, r.Owner, r.Project).Scan(&id, &deleted)
	if err != nil {
		return err
	}
	if deleted {
		return resultConflict()
	}
	var pending bool
	if err = q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM asset_reference_intents WHERE owner_user_id=? AND reference_set_id=? AND state='prepared' AND expected_resource_revision>=0)`, r.Owner, id).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return fault.New(409, "visual_canvas_pending", "画布存在未完成引用变更")
	}
	return nil
}
func resultAsset(ctx context.Context, q query, owner, id string) (assets.Asset, error) {
	var a assets.Asset
	err := q.QueryRowContext(ctx, `SELECT id,owner_user_id,original_filename,display_name,media_kind,mime_type,byte_size,revision,storage_key,storage_version,project_id,galgame_project_id,video_editor_project_id,motion_compositor_project_id,folder_id,CAST(created_at AS TEXT),CAST(updated_at AS TEXT) FROM visual_assets WHERE owner_user_id=? AND id=?`, owner, id).Scan(&a.ID, &a.OwnerID, &a.OriginalFilename, &a.DisplayName, &a.Kind, &a.MIMEType, &a.ByteSize, &a.Revision, &a.StorageKey, &a.StorageVersion, &a.ProjectID, &a.GalgameProjectID, &a.VideoProjectID, &a.MotionProjectID, &a.FolderID, &a.CreatedAt, &a.UpdatedAt)
	return a, err
}
func lookupResultFile(ctx context.Context, q query, r generationresult.Request) (*generationresult.Record, error) {
	fp, err := r.Fingerprint()
	if err != nil {
		return nil, err
	}
	var stored, assetID, raw string
	err = q.QueryRowContext(ctx, `SELECT fingerprint,asset_id,result FROM asset_upload_receipts WHERE owner_user_id=? AND id=?`, r.Owner, r.ReceiptID()).Scan(&stored, &assetID, &raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if stored != fp {
		return nil, resultConflict()
	}
	record, err := generationresult.ParseRecord([]byte(raw))
	if err != nil {
		return nil, err
	}
	roundtrip, err := record.PrivateJSON()
	if err != nil || !bytes.Equal(roundtrip, []byte(raw)) {
		return nil, resultConflict()
	}
	actual, err := record.Request.Fingerprint()
	if err != nil || actual != fp || record.Request.ReceiptID() != r.ReceiptID() {
		return nil, resultConflict()
	}
	if record.Asset == nil {
		if assetID != "" {
			return nil, resultConflict()
		}
	} else if assetID != record.Asset.ID {
		return nil, resultConflict()
	}
	if record.State == "published" {
		row, err := resultAsset(ctx, q, r.Owner, assetID)
		if err != nil {
			return nil, err
		}
		if row != *record.Asset {
			return nil, resultConflict()
		}
	}
	return &record, nil
}
func (r *GenerationResultFileStore) Lookup(ctx context.Context, scope generationresult.Request) (*generationresult.Record, error) {
	return lookupResultFile(ctx, r.db, scope)
}

// Claim returns created only after a known COMMIT and exact in-transaction
// readback. Restored/imported records can only observe; they never restart I/O.
func (r *GenerationResultFileStore) Claim(ctx context.Context, scope generationresult.Request) (record generationresult.Record, created bool, err error) {
	fp, err := scope.Fingerprint()
	if err != nil {
		return record, false, err
	}
	err = sqlite.Transaction(ctx, r.db, func(tx *sql.Tx) error {
		prior, err := lookupResultFile(ctx, tx, scope)
		if err != nil {
			return err
		}
		if prior != nil {
			record = *prior
			return nil
		}
		if err = resultProjectWritable(ctx, tx, scope); err != nil {
			return err
		}
		candidate := generationresult.Record{Request: scope, State: "writing"}
		body, err := candidate.PrivateJSON()
		if err != nil {
			return err
		}
		if err = resultWriteOne(ctx, tx, `INSERT INTO asset_upload_receipts(id,owner_user_id,fingerprint,asset_id,result,created_at) VALUES(?,?,?,'',?,?)`, scope.ReceiptID(), scope.Owner, fp, string(body), stamp()); err != nil {
			return err
		}
		saved, err := lookupResultFile(ctx, tx, scope)
		if err != nil {
			return err
		}
		if saved == nil || saved.State != "writing" {
			return resultConflict()
		}
		record = *saved
		created = true
		return nil
	})
	if err != nil {
		return generationresult.Record{}, false, err
	}
	return record, created, nil
}
func (r *GenerationResultFileStore) Staged(ctx context.Context, scope generationresult.Request, asset assets.Asset) error {
	if err := generationresult.ValidateAsset(scope, asset); err != nil {
		return err
	}
	return sqlite.Transaction(ctx, r.db, func(tx *sql.Tx) error {
		prior, err := lookupResultFile(ctx, tx, scope)
		if err != nil {
			return err
		}
		if prior == nil || prior.State != "writing" {
			return resultConflict()
		}
		next := generationresult.Record{Request: scope, State: "staged", Asset: &asset}
		body, err := next.PrivateJSON()
		if err != nil {
			return err
		}
		if err = resultWriteOne(ctx, tx, `UPDATE asset_upload_receipts SET asset_id=?,result=? WHERE owner_user_id=? AND id=? AND asset_id=''`, asset.ID, string(body), scope.Owner, scope.ReceiptID()); err != nil {
			return err
		}
		saved, err := lookupResultFile(ctx, tx, scope)
		if err != nil {
			return err
		}
		if saved == nil || saved.State != "staged" || saved.Asset == nil || *saved.Asset != asset {
			return resultConflict()
		}
		return nil
	})
}
func (r *GenerationResultFileStore) Publish(ctx context.Context, scope generationresult.Request, asset assets.Asset) (result generationresult.Published, err error) {
	if err = scope.Validate(); err != nil {
		return result, &generationresult.KnownRollback{Cause: err}
	}
	if err = generationresult.ValidateAsset(scope, asset); err != nil {
		return result, &generationresult.KnownRollback{Cause: err}
	}
	err = sqlite.Transaction(ctx, r.db, func(tx *sql.Tx) error {
		prior, err := lookupResultFile(ctx, tx, scope)
		if err != nil {
			return err
		}
		if prior == nil || prior.Asset == nil || *prior.Asset != asset {
			return resultConflict()
		}
		if prior.State == "published" {
			result = generationresult.Published{Asset: *prior.Asset, ReceiptID: scope.ReceiptID()}
			return nil
		}
		if prior.State != "staged" {
			return resultConflict()
		}
		if err = resultProjectWritable(ctx, tx, scope); err != nil {
			return err
		}
		if err = resultWriteOne(ctx, tx, `INSERT INTO visual_assets(id,owner_user_id,project_id,original_filename,display_name,storage_key,storage_version,media_kind,mime_type,byte_size,revision,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,0,?,?)`, asset.ID, asset.OwnerID, asset.ProjectID.String, asset.OriginalFilename, asset.DisplayName, asset.StorageKey, asset.StorageVersion, asset.Kind, asset.MIMEType, asset.ByteSize, asset.CreatedAt, asset.UpdatedAt); err != nil {
			return err
		}
		next := generationresult.Record{Request: scope, State: "published", Asset: &asset}
		body, err := next.PrivateJSON()
		if err != nil {
			return err
		}
		if err = resultWriteOne(ctx, tx, `UPDATE asset_upload_receipts SET result=? WHERE owner_user_id=? AND id=? AND asset_id=?`, string(body), scope.Owner, scope.ReceiptID(), asset.ID); err != nil {
			return err
		}
		saved, err := lookupResultFile(ctx, tx, scope)
		if err != nil {
			return err
		}
		if saved == nil || saved.State != "published" || saved.Asset == nil || *saved.Asset != asset {
			return resultConflict()
		}
		result = generationresult.Published{Asset: asset, ReceiptID: scope.ReceiptID()}
		return nil
	})
	if err != nil {
		var unknown *sqlite.CommitError
		if !errors.As(err, &unknown) {
			err = &generationresult.KnownRollback{Cause: err}
		}
		return generationresult.Published{}, err
	}
	return result, nil
}
