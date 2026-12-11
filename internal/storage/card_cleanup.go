package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

// CardCleanups reads the original durable receipts. Reading or restarting the
// app never replays a cleanup. Explicit retries retain unknown outcomes.
type CardCleanups struct {
	Projects *Projects
	Files    interface {
		RemoveVisualCardFile(context.Context, string, string, int64, func(context.Context) error) (assets.VisualCleanupFile, error)
	}
	References interface {
		Deliver(context.Context, string, string) error
	}
	mu sync.Mutex
}
type cleanupSnapshot struct {
	Out        project.CardCleanup
	References []string
	Data       map[string]string
}

func cleanupInvalid() error {
	return fault.New(503, "visual_card_cleanup_unconfirmed", "原清理回执无法完整核对，原记录与文件保留")
}
func cleanupIDs(raw string) ([]string, error) {
	var ids []string
	if json.Unmarshal([]byte(raw), &ids) != nil || ids == nil {
		return nil, cleanupInvalid()
	}
	for _, id := range ids {
		if id == "" || len(id) > 4096 {
			return nil, cleanupInvalid()
		}
	}
	return ids, nil
}
func cleanupObjects(raw string) ([]json.RawMessage, error) {
	var out []json.RawMessage
	if json.Unmarshal([]byte(raw), &out) != nil || out == nil {
		return nil, cleanupInvalid()
	}
	for _, item := range out {
		var obj map[string]json.RawMessage
		if json.Unmarshal(item, &obj) != nil || obj == nil {
			return nil, cleanupInvalid()
		}
	}
	return out, nil
}
func readCleanup(ctx context.Context, q deletionQuery, owner, id string) (out cleanupSnapshot, err error) {
	var deleted, changed, detached, refs string
	err = q.QueryRowContext(ctx, `SELECT deleted_card_ids,changed_cards,detached_documents,reference_request_ids FROM visual_card_cleanups WHERE owner_user_id=? AND request_id=?`, owner, id).Scan(&deleted, &changed, &detached, &refs)
	if errors.Is(err, sql.ErrNoRows) {
		return out, fault.New(404, "not_found", "清理记录不存在")
	}
	if err != nil {
		return out, err
	}
	out.Out.RequestID = id
	out.Out.Files = []project.CardCleanupFile{}
	out.Data = map[string]string{}
	if out.Out.DeletedCards, err = cleanupIDs(deleted); err != nil {
		return out, err
	}
	if out.Out.ChangedCards, err = cleanupObjects(changed); err != nil {
		return out, err
	}
	if out.Out.Detached, err = cleanupObjects(detached); err != nil {
		return out, err
	}
	if out.References, err = cleanupIDs(refs); err != nil {
		return out, err
	}
	seen := map[string]bool{}
	for _, ref := range out.References {
		if seen[ref] {
			continue
		}
		seen[ref] = true
		var state string
		e := q.QueryRowContext(ctx, `SELECT state FROM visual_canvas_reference_mutations WHERE owner_user_id=? AND request_id=?`, owner, ref).Scan(&state)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return out, e
		}
		if state != "delivered" {
			out.Out.PendingReferences++
		}
	}
	rows, err := q.QueryContext(ctx, `SELECT asset_id,revision,status,data FROM visual_card_cleanup_files WHERE owner_user_id=? AND request_id=? ORDER BY asset_id`, owner, id)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var item project.CardCleanupFile
		var raw string
		if err = rows.Scan(&item.ID, &item.Revision, &item.Status, &raw); err != nil {
			return out, err
		}
		// Legacy cleanup explicitly records -1 when an unpreviewed file was
		// skipped. It is evidence of retention, never deletion authority.
		if (item.Revision < 0 && !(item.Revision == -1 && item.Status == "skipped")) || (item.Status != "pending" && item.Status != "deleted" && item.Status != "skipped") {
			return out, cleanupInvalid()
		}
		var data struct {
			Title  string `json:"title"`
			Bytes  int64  `json:"byte_size"`
			Kind   string `json:"media_kind"`
			Reason string `json:"reason"`
		}
		if json.Unmarshal([]byte(raw), &data) != nil || data.Bytes < 0 {
			return out, cleanupInvalid()
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal([]byte(raw), &fields) != nil || fields == nil {
			return out, cleanupInvalid()
		}
		for key := range fields {
			if key != "title" && key != "byte_size" && key != "media_kind" && key != "reason" {
				return out, cleanupInvalid()
			}
		}
		item.Title = data.Title
		item.Bytes = data.Bytes
		item.Kind = data.Kind
		if item.Kind == "" {
			item.Kind = "unknown"
		}
		item.Reason = data.Reason
		out.Out.Files = append(out.Out.Files, item)
		out.Data[item.ID] = raw
	}
	return out, rows.Err()
}
func (s *CardCleanups) snapshot(ctx context.Context, owner, id string) (out cleanupSnapshot, err error) {
	tx, err := s.Projects.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out, err = readCleanup(ctx, tx, owner, id)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}
func (s *CardCleanups) Status(ctx context.Context, owner, id string) (project.CardCleanup, error) {
	out, e := s.snapshot(ctx, owner, id)
	return out.Out, e
}
func (s *CardCleanups) Pending(ctx context.Context, owner string) ([]project.CardCleanupSummary, error) {
	tx, err := s.Projects.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT request_id FROM visual_card_cleanups WHERE owner_user_id=? ORDER BY request_id`, owner)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	result := []project.CardCleanupSummary{}
	for _, id := range ids {
		snap, e := readCleanup(ctx, tx, owner, id)
		if e != nil {
			return nil, e
		}
		pending := 0
		for _, f := range snap.Out.Files {
			if f.Status == "pending" {
				pending++
			}
		}
		if pending > 0 || snap.Out.PendingReferences > 0 {
			result = append(result, project.CardCleanupSummary{RequestID: id, Deleted: len(snap.Out.DeletedCards), Files: pending, References: snap.Out.PendingReferences})
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}
func (s *CardCleanups) Retry(ctx context.Context, owner, id string, fresh func(context.Context) error) (project.CardCleanup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fresh == nil {
		return project.CardCleanup{}, cleanupInvalid()
	}
	if e := fresh(ctx); e != nil {
		return project.CardCleanup{}, e
	}
	snap, e := s.snapshot(ctx, owner, id)
	if e != nil {
		return project.CardCleanup{}, e
	}
	if snap.Out.PendingReferences > 0 {
		if s.References == nil {
			return snap.Out, nil
		}
		for _, ref := range snap.References {
			if e = s.References.Deliver(ctx, owner, ref); e != nil {
				break
			}
		}
		if e = fresh(ctx); e != nil {
			return project.CardCleanup{}, e
		}
		snap, e = s.snapshot(ctx, owner, id)
		if e != nil {
			return project.CardCleanup{}, e
		}
		if snap.Out.PendingReferences > 0 {
			return snap.Out, nil
		}
	}
	if s.Files == nil {
		return snap.Out, nil
	}
	for _, file := range snap.Out.Files {
		if file.Status != "pending" {
			continue
		}
		if e = fresh(ctx); e != nil {
			return project.CardCleanup{}, e
		}
		result, err := s.Files.RemoveVisualCardFile(ctx, owner, file.ID, file.Revision, fresh)
		if err != nil {
			// No acknowledgement on an unavailable or unknown cross-store outcome.
			if e = fresh(ctx); e != nil {
				return project.CardCleanup{}, e
			}
			continue
		}
		if result.ID != file.ID || result.ByteSize < 0 || result.Revision < 0 || (result.Status == "deleted" && result.Revision != file.Revision) || (result.Status != "deleted" && result.Status != "skipped") {
			return project.CardCleanup{}, cleanupInvalid()
		}
		data, err := json.Marshal(map[string]any{"title": result.Title, "byte_size": result.ByteSize, "media_kind": result.Kind, "reason": result.Reason})
		if err != nil {
			return project.CardCleanup{}, err
		}
		e = sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
			if e := fresh(ctx); e != nil {
				return e
			}
			updated, e := tx.ExecContext(ctx, `UPDATE visual_card_cleanup_files SET status=?,data=? WHERE owner_user_id=? AND request_id=? AND asset_id=? AND revision=? AND status='pending' AND data=?`, result.Status, string(data), owner, id, file.ID, file.Revision, snap.Data[file.ID])
			if e != nil {
				return e
			}
			n, e := updated.RowsAffected()
			if e != nil {
				return e
			}
			if n != 1 {
				return cleanupInvalid()
			}
			return fresh(ctx)
		})
		if e != nil {
			return project.CardCleanup{}, e
		}
	}
	if e = fresh(ctx); e != nil {
		return project.CardCleanup{}, e
	}
	return s.Status(ctx, owner, id)
}
