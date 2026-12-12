package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

type assetCopyOperation struct {
	owner, id, targetProject string
	input                    LibraryImportInput
}

type assetCopyReceipt struct {
	ID     string `json:"id"`
	SHA256 string `json:"sha256"`
}

func assetCopyConflict() error {
	return fault.New(409, "idempotency_conflict", "同一导入编号的来源、目标或原件已变化，请核对目标文件")
}

// Bind both the selection and the ordered destination IDs. Operations with
// equal file bytes but different sources, order, names or folders are distinct.
func (op assetCopyOperation) fingerprint(body string) string {
	raw, _ := json.Marshal([]any{op.owner, op.id, op.targetProject, op.input, body})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (op assetCopyOperation) lookup(ctx context.Context, q query) ([]assetCopyReceipt, error) {
	var fp, first, body string
	err := q.QueryRowContext(ctx, `SELECT fingerprint,asset_id,result FROM asset_upload_receipts WHERE owner_user_id=? AND id=?`, op.owner, op.id).Scan(&fp, &first, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var prior []assetCopyReceipt
	if len(body) > 64<<10 || fp != op.fingerprint(body) || json.Unmarshal([]byte(body), &prior) != nil || len(prior) == 0 || len(prior) != len(op.input.AssetIDs) || prior[0].ID != first {
		return nil, assetCopyConflict()
	}
	return prior, nil
}

func (op assetCopyOperation) record(ctx context.Context, tx *sql.Tx, files []stagedAssetCopy) error {
	receipts := make([]assetCopyReceipt, 0, len(files))
	for _, copy := range files {
		receipts = append(receipts, assetCopyReceipt{ID: copy.target.ID, SHA256: copy.sha})
	}
	raw, err := json.Marshal(receipts)
	if err != nil {
		return err
	}
	return writeAssetRow(ctx, tx, assetCopyConflict, `INSERT INTO asset_upload_receipts(id,owner_user_id,fingerprint,asset_id,result,created_at) VALUES(?,?,?,?,?,?)`, op.id, op.owner, op.fingerprint(string(raw)), receipts[0].ID, string(raw), stamp())
}

func (s ProjectAssetLinks) replayAssetCopy(ctx context.Context, op assetCopyOperation, prior []assetCopyReceipt, fresh func(context.Context) error) ([]assets.File, error) {
	out := make([]assets.File, 0, len(prior))
	for _, receipt := range prior {
		asset, err := s.Files.Originals.Describe(ctx, op.owner, receipt.ID)
		if err != nil {
			return nil, err
		}
		if (op.targetProject == "" && !libraryOriginal(asset)) || (op.targetProject != "" && !assetInProject(asset, op.targetProject)) {
			return nil, assetCopyConflict()
		}
		if err = s.Files.verifyOriginal(ctx, asset, receipt.SHA256, fresh, assetCopyConflict); err != nil {
			return nil, err
		}
		out = append(out, asset.File())
	}
	if err := s.checkCopy(ctx, op, fresh); err != nil {
		return nil, err
	}
	return out, nil
}
