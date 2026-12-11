package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/google/uuid"
)

const projectUploadFormat = "visual-project-file-upload-v1"

type projectUploadScope struct {
	Owner, Project, RequestID, Filename, MIME, Kind, Name, SHA256 string
	Bytes                                                         int64
	Folder                                                        *string
}

func (s projectUploadScope) receiptID() string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(projectUploadFormat+"\x00"+s.Owner+"\x00"+s.RequestID)).String()
}
func (s projectUploadScope) fingerprint() string {
	raw, _ := json.Marshal(s)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// The public Asset representation intentionally hides custody. This private
// versioned receipt explicitly retains the entire published original record.
type projectUploadOriginal struct {
	ID, Owner, Filename, Name, Kind, MIME, Key, Created, Updated string
	Bytes, Revision, Version                                     int64
	Project, Folder                                              sql.NullString
}

func projectOriginal(a assets.Asset) projectUploadOriginal {
	return projectUploadOriginal{a.ID, a.OwnerID, a.OriginalFilename, a.DisplayName, a.Kind, a.MIMEType, a.StorageKey, a.CreatedAt, a.UpdatedAt, a.ByteSize, a.Revision, a.StorageVersion, a.ProjectID, a.FolderID}
}
func (a projectUploadOriginal) asset() assets.Asset {
	return assets.Asset{ID: a.ID, OwnerID: a.Owner, OriginalFilename: a.Filename, DisplayName: a.Name, Kind: a.Kind, MIMEType: a.MIME, StorageKey: a.Key, CreatedAt: a.Created, UpdatedAt: a.Updated, ByteSize: a.Bytes, Revision: a.Revision, StorageVersion: a.Version, ProjectID: a.Project, FolderID: a.Folder}
}

type projectUploadReceipt struct {
	Format   string
	Scope    projectUploadScope
	State    string
	Original *projectUploadOriginal
}

func projectUploadPending() error {
	return fault.New(503, "project_upload_unconfirmed", "项目文件提交结果尚未确认；保留原件并核对已有回执")
}
func projectUploadConflict() error {
	return fault.New(409, "idempotency_conflict", "同一上传编号与原文件、项目或元数据不匹配")
}
func projectUploadRead(ctx context.Context, q query, in projectUploadScope) (*projectUploadReceipt, error) {
	var fp, id, body string
	err := q.QueryRowContext(ctx, `SELECT fingerprint,asset_id,result FROM asset_upload_receipts WHERE owner_user_id=? AND id=?`, in.Owner, in.receiptID()).Scan(&fp, &id, &body)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if fp != in.fingerprint() {
		return nil, projectUploadConflict()
	}
	var out projectUploadReceipt
	dec := json.NewDecoder(bytes.NewBufferString(body))
	dec.DisallowUnknownFields()
	if dec.Decode(&out) != nil || dec.Decode(new(any)) != io.EOF {
		return nil, projectUploadConflict()
	}
	raw, _ := json.Marshal(out)
	if string(raw) != body || out.Format != projectUploadFormat || out.Scope.fingerprint() != fp || out.Scope.receiptID() != in.receiptID() {
		return nil, projectUploadConflict()
	}
	if out.State != "writing" && out.State != "staged" && out.State != "published" {
		return nil, projectUploadConflict()
	}
	if out.State == "writing" {
		if out.Original != nil || id != "" {
			return nil, projectUploadConflict()
		}
	} else {
		if out.Original == nil || out.Original.ID != id {
			return nil, projectUploadConflict()
		}
		a := out.Original.asset()
		if err = validateProjectUploadAsset(in, a); err != nil {
			return nil, err
		}
		if out.State == "published" {
			row, e := resultAsset(ctx, q, in.Owner, id)
			if e != nil {
				return nil, e
			}
			if row != a {
				return nil, projectUploadConflict()
			}
		}
	}
	return &out, nil
}
func validateProjectUploadAsset(in projectUploadScope, a assets.Asset) error {
	if a.ID == "" || a.OwnerID != in.Owner || a.ProjectID != (sql.NullString{String: in.Project, Valid: true}) || a.GalgameProjectID.Valid || a.VideoProjectID.Valid || a.MotionProjectID.Valid || a.OriginalFilename != in.Filename || a.DisplayName != in.Name || a.Kind != in.Kind || a.MIMEType != in.MIME || a.ByteSize != in.Bytes || a.Revision != 0 || a.StorageKey == "" || a.StorageVersion != 2 || a.CreatedAt == "" || a.UpdatedAt == "" {
		return projectUploadConflict()
	}
	folder := sql.NullString{}
	if in.Folder != nil {
		folder = sql.NullString{String: *in.Folder, Valid: true}
	}
	if a.FolderID != folder {
		return projectUploadConflict()
	}
	return nil
}
func (s *ProjectFiles) claimUpload(ctx context.Context, in projectUploadScope) (record projectUploadReceipt, created bool, err error) {
	err = sqlite.Transaction(ctx, s.DB, func(tx *sql.Tx) error {
		prior, e := projectUploadRead(ctx, tx, in)
		if e != nil {
			return e
		}
		if prior != nil {
			record = *prior
			return nil
		}
		if e = projectWritable(ctx, tx, in.Owner, in.Project); e != nil {
			return e
		}
		if e = projectFolder(ctx, tx, in.Owner, in.Project, in.Folder); e != nil {
			return e
		}
		record = projectUploadReceipt{Format: projectUploadFormat, Scope: in, State: "writing"}
		raw, _ := json.Marshal(record)
		if e = resultWriteOne(ctx, tx, `INSERT INTO asset_upload_receipts(id,owner_user_id,fingerprint,asset_id,result,created_at) VALUES(?,?,?,'',?,?)`, in.receiptID(), in.Owner, in.fingerprint(), string(raw), stamp()); e != nil {
			return e
		}
		saved, e := projectUploadRead(ctx, tx, in)
		if e != nil {
			return e
		}
		if saved == nil || saved.State != "writing" {
			return projectUploadConflict()
		}
		created = true
		return nil
	})
	if err != nil {
		return projectUploadReceipt{}, false, err
	}
	return
}
func (s *ProjectFiles) stageUpload(ctx context.Context, in projectUploadScope, a assets.Asset) error {
	if err := validateProjectUploadAsset(in, a); err != nil {
		return err
	}
	return sqlite.Transaction(ctx, s.DB, func(tx *sql.Tx) error {
		prior, e := projectUploadRead(ctx, tx, in)
		if e != nil {
			return e
		}
		if prior == nil || prior.State != "writing" {
			return projectUploadConflict()
		}
		original := projectOriginal(a)
		next := projectUploadReceipt{projectUploadFormat, in, "staged", &original}
		raw, _ := json.Marshal(next)
		if e = resultWriteOne(ctx, tx, `UPDATE asset_upload_receipts SET asset_id=?,result=? WHERE owner_user_id=? AND id=? AND asset_id=''`, a.ID, string(raw), in.Owner, in.receiptID()); e != nil {
			return e
		}
		saved, e := projectUploadRead(ctx, tx, in)
		if e != nil {
			return e
		}
		if saved == nil || saved.State != "staged" || *saved.Original != original {
			return projectUploadConflict()
		}
		return nil
	})
}

type projectPublishRollback struct{ error }

func (s *ProjectFiles) publishUpload(ctx context.Context, in projectUploadScope, a assets.Asset) error {
	err := sqlite.Transaction(ctx, s.DB, func(tx *sql.Tx) error {
		prior, e := projectUploadRead(ctx, tx, in)
		if e != nil {
			return e
		}
		if prior == nil || prior.State != "staged" || prior.Original.asset() != a {
			return projectUploadConflict()
		}
		if e = projectWritable(ctx, tx, in.Owner, in.Project); e != nil {
			return e
		}
		if e = projectFolder(ctx, tx, in.Owner, in.Project, in.Folder); e != nil {
			return e
		}
		if e = resultWriteOne(ctx, tx, `INSERT INTO visual_assets(id,owner_user_id,project_id,folder_id,original_filename,display_name,storage_key,storage_version,media_kind,mime_type,byte_size,revision,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,0,?,?)`, a.ID, a.OwnerID, a.ProjectID, a.FolderID, a.OriginalFilename, a.DisplayName, a.StorageKey, a.StorageVersion, a.Kind, a.MIMEType, a.ByteSize, a.CreatedAt, a.UpdatedAt); e != nil {
			return e
		}
		prior.State = "published"
		raw, _ := json.Marshal(prior)
		if e = resultWriteOne(ctx, tx, `UPDATE asset_upload_receipts SET result=? WHERE owner_user_id=? AND id=? AND asset_id=?`, string(raw), in.Owner, in.receiptID(), a.ID); e != nil {
			return e
		}
		saved, e := projectUploadRead(ctx, tx, in)
		if e != nil {
			return e
		}
		if saved == nil || saved.State != "published" {
			return projectUploadConflict()
		}
		return nil
	})
	if err != nil {
		var unknown *sqlite.CommitError
		if !errors.As(err, &unknown) {
			return projectPublishRollback{err}
		}
	}
	return err
}
