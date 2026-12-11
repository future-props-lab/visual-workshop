package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/coregeneration"
	"github.com/future-props-lab/visual-workshop/internal/schema"
)

// GenerationUploadJournal stores only this provider's private, scoped upload
// intent and observed receipts. It never performs IO against Core or grants an
// execution permit. In particular, reading a prepared row cannot mint a lease.
type GenerationUploadJournal struct{ db *sql.DB }

func NewGenerationUploadJournal(ctx context.Context, db *sql.DB) (*GenerationUploadJournal, error) {
	if db == nil {
		return nil, generationUploadUnconfirmed()
	}
	if err := sqlite.Check(ctx, db, "visual", schema.Registries()["visual"]); err != nil {
		return nil, err
	}
	return &GenerationUploadJournal{db}, nil
}
func generationUploadUnconfirmed() error {
	return fault.New(409, "generation_upload_journal_unconfirmed", "原件上传回执未确认，不重新领取或覆盖")
}
func uploadInputFingerprint(input coregeneration.UploadInput) (string, error) {
	if err := coregeneration.ValidateUploadSet([]coregeneration.UploadInput{input}); err != nil {
		return "", err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
func encodeUploadRecord(record coregeneration.UploadRecord) ([]byte, error) {
	if err := coregeneration.ValidateUploadRecord(record); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	if len(raw) > 32<<10 {
		return nil, generationUploadUnconfirmed()
	}
	return raw, nil
}
func readUploadRecord(ctx context.Context, q query, key string) (coregeneration.UploadRecord, error) {
	var out coregeneration.UploadRecord
	var owner, fp string
	var sequence int64
	var raw []byte
	err := q.QueryRowContext(ctx, `SELECT owner_user_id,input_sha256,sequence,value FROM visual_native_generation_uploads WHERE id=?`, key).Scan(&owner, &fp, &sequence, &raw)
	if err == sql.ErrNoRows {
		return out, fault.New(404, "not_found", "原件上传回执不存在")
	}
	if err != nil {
		return out, err
	}
	if len(raw) > 32<<10 || json.Unmarshal(raw, &out) != nil {
		return coregeneration.UploadRecord{}, generationUploadUnconfirmed()
	}
	canonical, err := encodeUploadRecord(out)
	if err != nil {
		return coregeneration.UploadRecord{}, err
	}
	actual, err := uploadInputFingerprint(out.Input)
	if err != nil || !bytes.Equal(raw, canonical) || out.Input.Key() != key || out.Input.Owner != owner || out.Sequence != sequence || actual != fp {
		return coregeneration.UploadRecord{}, generationUploadUnconfirmed()
	}
	return out, nil
}
func (j *GenerationUploadJournal) Read(ctx context.Context, key string) (coregeneration.UploadRecord, error) {
	return readUploadRecord(ctx, j.db, key)
}
func (j *GenerationUploadJournal) Admit(ctx context.Context, input coregeneration.UploadInput) (coregeneration.UploadRecord, bool, error) {
	var out coregeneration.UploadRecord
	fp, err := uploadInputFingerprint(input)
	if err != nil {
		return out, false, err
	}
	created := false
	err = sqlite.Transaction(ctx, j.db, func(tx *sql.Tx) error {
		prior, err := readUploadRecord(ctx, tx, input.Key())
		if err == nil {
			if prior.Input != input {
				return generationUploadUnconfirmed()
			}
			out = prior
			return nil
		}
		var problem *fault.Error
		if !errors.As(err, &problem) || problem.Status != 404 || problem.Code != "not_found" {
			return err
		}
		out = coregeneration.UploadRecord{Input: input, Phase: "prepared"}
		raw, err := encodeUploadRecord(out)
		if err != nil {
			return err
		}
		if err = generationUploadOne(ctx, tx, `INSERT INTO visual_native_generation_uploads(id,owner_user_id,input_sha256,sequence,value) VALUES(?,?,?,0,?)`, input.Key(), input.Owner, fp, string(raw)); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		return out, false, err
	}
	return out, created, nil
}
func (j *GenerationUploadJournal) CompareAndSwap(ctx context.Context, before, after coregeneration.UploadRecord) error {
	prior, err := encodeUploadRecord(before)
	if err != nil {
		return err
	}
	next, err := encodeUploadRecord(after)
	if err != nil {
		return err
	}
	if err := coregeneration.ValidateUploadTransition(before, after); err != nil {
		return err
	}
	fp, err := uploadInputFingerprint(before.Input)
	if err != nil {
		return err
	}
	return sqlite.Transaction(ctx, j.db, func(tx *sql.Tx) error {
		return generationUploadOne(ctx, tx, `UPDATE visual_native_generation_uploads SET sequence=?,value=? WHERE id=? AND owner_user_id=? AND input_sha256=? AND sequence=? AND value=?`, after.Sequence, string(next), before.Input.Key(), before.Input.Owner, fp, before.Sequence, string(prior))
	})
}

func generationUploadOne(ctx context.Context, tx *sql.Tx, statement string, args ...any) error {
	result, err := tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return generationUploadUnconfirmed()
	}
	return nil
}
