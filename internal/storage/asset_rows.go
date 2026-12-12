package storage

import (
	"context"
	"database/sql"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
)

// Read the same custody fields for generation receipts, project uploads and
// project-to-library copies, including when rechecking inside a transaction.
func ownedAssetRow(ctx context.Context, q query, owner, id string) (assets.Asset, error) {
	var a assets.Asset
	err := q.QueryRowContext(ctx, `SELECT id,owner_user_id,original_filename,display_name,media_kind,mime_type,byte_size,revision,storage_key,storage_version,project_id,galgame_project_id,video_editor_project_id,motion_compositor_project_id,folder_id,CAST(created_at AS TEXT),CAST(updated_at AS TEXT) FROM visual_assets WHERE owner_user_id=? AND id=?`, owner, id).Scan(&a.ID, &a.OwnerID, &a.OriginalFilename, &a.DisplayName, &a.Kind, &a.MIMEType, &a.ByteSize, &a.Revision, &a.StorageKey, &a.StorageVersion, &a.ProjectID, &a.GalgameProjectID, &a.VideoProjectID, &a.MotionProjectID, &a.FolderID, &a.CreatedAt, &a.UpdatedAt)
	return a, err
}

func insertOwnedAsset(ctx context.Context, tx *sql.Tx, a assets.Asset, conflict func() error) error {
	return writeAssetRow(ctx, tx, conflict, `INSERT INTO visual_assets(id,owner_user_id,project_id,folder_id,original_filename,display_name,storage_key,storage_version,media_kind,mime_type,byte_size,revision,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,0,?,?)`, a.ID, a.OwnerID, a.ProjectID, a.FolderID, a.OriginalFilename, a.DisplayName, a.StorageKey, a.StorageVersion, a.Kind, a.MIMEType, a.ByteSize, a.CreatedAt, a.UpdatedAt)
}

func writeAssetRow(ctx context.Context, tx *sql.Tx, conflict func() error, statement string, args ...any) error {
	changed, err := tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return err
	}
	n, err := changed.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return conflict()
	}
	return nil
}
