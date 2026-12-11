package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func cardDeletionFingerprint(in project.CardDeletionInput) (string, error) {
	raw, e := json.Marshal(in)
	if e != nil {
		return "", e
	}
	var value map[string]any
	if decodeDeletion(string(raw), &value) != nil {
		return "", cardDeletionUnconfirmed()
	}
	if !in.Force {
		delete(value, "force_unlink")
	}
	raw, e = jsonio.PythonJSON(value)
	if e != nil {
		return "", e
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
func (s *CardDeletions) prior(ctx context.Context, owner, request, fingerprint string) (bool, error) {
	var got string
	e := s.Projects.db.QueryRowContext(ctx, `SELECT fingerprint FROM visual_card_cleanups WHERE owner_user_id=? AND request_id=?`, owner, request).Scan(&got)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	if got != fingerprint {
		return false, fault.New(409, "visual_card_cleanup_changed", "同一请求标识不能用于不同删除操作")
	}
	return true, nil
}
func cardDeletionSelection(snap cardDeleteSnapshot, in project.CardDeletionInput) ([]deletionCardRow, error) {
	selected := map[string]bool{}
	for _, id := range in.Cards {
		if !slices.Contains(in.Preview, id) {
			return nil, cardDeletionChanged()
		}
		selected[id] = true
	}
	impact := project.DeletionImpact{Cards: []project.DeletionCard{}}
	for _, item := range snap.Impact.Cards {
		var card map[string]any
		if decodeDeletion(string(item.Card), &card) != nil {
			return nil, cardDeletionUnconfirmed()
		}
		id := fieldString(card, "id")
		if selected[id] && (!item.InScope || item.Blocked != "") {
			return nil, fault.New(409, "visual_card_cleanup_changed", fieldString(card, "title")+"："+item.Blocked)
		}
		impact.Cards = append(impact.Cards, project.DeletionCard{Card: card, InScope: item.InScope, UsedBy: []project.DeletionUse{}})
	}
	// Shared provider succession rules. Empty project scope deliberately retains
	// source_project_id, source snapshots, candidate task IDs and media placement.
	rows, _, e := deletionCards(deletionSnapshot{Impact: impact, Cards: snap.Cards}, project.DeletionInput{DeleteCards: in.Cards, Replacements: in.Replacements}, "")
	if e != nil {
		return nil, cardDeletionChanged()
	}
	return rows, nil
}
func cardDeletionWriteOne(ctx context.Context, tx *sql.Tx, statement string, args ...any) error {
	r, e := tx.ExecContext(ctx, statement, args...)
	if e != nil {
		return e
	}
	n, e := r.RowsAffected()
	if e != nil {
		return e
	}
	if n != 1 {
		return cardDeletionUnconfirmed()
	}
	return nil
}
func applyCardDocumentDetach(ctx context.Context, tx *sql.Tx, d cardDeleteDoc) error {
	if d.Count == 0 {
		return nil
	}
	assign := []string{}
	args := []any{}
	for _, f := range strings.Split(d.Spec.fields, ",") {
		assign = append(assign, f+"=?")
		if f == "card_id" {
			args = append(args, d.After[f])
		} else {
			b, e := json.Marshal(d.After[f])
			if e != nil {
				return e
			}
			args = append(args, string(b))
		}
	}
	assign = append(assign, "revision=?")
	args = append(args, d.Revision+1)
	if d.Spec.updated {
		assign = append(assign, "updated_at=?")
		args = append(args, stamp())
	}
	args = append(args, d.ID, d.Revision)
	if e := cardDeletionWriteOne(ctx, tx, "UPDATE "+d.Spec.table+" SET "+strings.Join(assign, ",")+" WHERE "+d.Spec.id+"=? AND revision=?", args...); e != nil {
		return e
	}
	// RowsAffected alone cannot prove a trigger did not replace the requested data.
	cols := []string{"revision"}
	fields := strings.Split(d.Spec.fields, ",")
	for _, f := range fields {
		cols = append(cols, "CAST("+f+" AS TEXT)")
	}
	var rev int64
	actual := make([]sql.NullString, len(fields))
	dest := []any{&rev}
	for i := range actual {
		dest = append(dest, &actual[i])
	}
	if e := tx.QueryRowContext(ctx, "SELECT "+strings.Join(cols, ",")+" FROM "+d.Spec.table+" WHERE "+d.Spec.id+"=?", d.ID).Scan(dest...); e != nil {
		return e
	}
	if rev != d.Revision+1 {
		return cardDeletionUnconfirmed()
	}
	for i, f := range fields {
		var value any
		if actual[i].Valid {
			if f == "card_id" {
				value = actual[i].String
			} else if decodeDeletion(actual[i].String, &value) != nil {
				return cardDeletionUnconfirmed()
			}
		}
		if hashValue(value) != hashValue(d.After[f]) {
			return cardDeletionUnconfirmed()
		}
	}
	return nil
}
func (s *CardDeletions) Delete(ctx context.Context, owner string, in project.CardDeletionInput, fresh func(context.Context) error) (project.CardCleanup, error) {
	var zero project.CardCleanup
	if fresh == nil || s.Cleanup == nil {
		return zero, cardDeletionUnconfirmed()
	}
	if in.Replacements == nil {
		in.Replacements = map[string]string{}
	}
	if in.FileRevisions == nil {
		in.FileRevisions = map[string]int64{}
	}
	raw, e := json.Marshal(in)
	if e != nil {
		return zero, e
	}
	in, e = project.DecodeCardDeletion(raw)
	if e != nil {
		return zero, e
	}
	if e = fresh(ctx); e != nil {
		return zero, e
	}
	fp, e := cardDeletionFingerprint(in)
	if e != nil {
		return zero, e
	}
	if found, e := s.prior(ctx, owner, in.Request, fp); e != nil {
		return zero, e
	} else if found {
		if e = fresh(ctx); e != nil {
			return zero, e
		}
		return s.Cleanup.Status(ctx, owner, in.Request)
	}
	preview, e := s.snapshot(ctx, owner, project.CardSelection{Cards: in.Preview, Force: in.Force})
	if e != nil {
		return zero, e
	}
	if preview.Impact.Confirmation != in.Confirmation {
		return zero, cardDeletionChanged()
	}
	retained, e := cardDeletionSelection(preview, in)
	if e != nil {
		return zero, e
	}
	for id := range in.FileRevisions {
		if !preview.Assets[id] {
			return zero, cardDeletionChanged()
		}
	}
	actual, e := s.snapshot(ctx, owner, in.CardSelection)
	if e != nil {
		return zero, e
	}
	selected := map[string]bool{}
	for _, id := range in.Cards {
		selected[id] = true
	}
	metadata := map[string]map[string]any{}
	if in.DeleteFiles && s.Files != nil {
		for id := range actual.Assets {
			if _, ok := in.FileRevisions[id]; !ok {
				continue
			}
			file, e := s.Files.InspectVisualCardFile(ctx, owner, id, fresh)
			if e == nil {
				metadata[id] = map[string]any{"title": file.Title, "byte_size": file.ByteSize, "media_kind": file.Kind}
			} else if auth := fresh(ctx); auth != nil {
				return zero, auth
			}
		}
	}
	prepared, e := s.prepare(ctx, owner, actual, selected, retained, fresh)
	if e != nil {
		return zero, e
	}
	ignore := map[string]bool{}
	refs := []string{}
	for _, p := range prepared {
		ignore[p.Value.RequestID] = true
		refs = append(refs, p.Value.RequestID)
	}
	committedElsewhere := false
	e = sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		var got string
		err := tx.QueryRowContext(ctx, `SELECT fingerprint FROM visual_card_cleanups WHERE owner_user_id=? AND request_id=?`, owner, in.Request).Scan(&got)
		if err == nil {
			if got != fp {
				return cardDeletionChanged()
			}
			committedElsewhere = true
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		current, err := cardDeleteSnapshotAt(ctx, tx, owner, project.CardSelection{Cards: in.Preview, Force: in.Force}, ignore)
		if err != nil {
			return err
		}
		if current.Impact.Confirmation != in.Confirmation {
			return cardDeletionChanged()
		}
		next, err := cardDeletionSelection(current, in)
		if err != nil {
			return err
		}
		chosen, err := cardDeleteSnapshotAt(ctx, tx, owner, in.CardSelection, ignore)
		if err != nil {
			return err
		}
		if hashValue(chosen.Docs) != hashValue(actual.Docs) || hashValue(chosen.Tasks) != hashValue(actual.Tasks) {
			return cardDeletionChanged()
		}
		if err = fresh(ctx); err != nil {
			return err
		}
		detached := []project.DetachedDocument{}
		for _, d := range chosen.Docs {
			if d.Count > 0 {
				if err = applyCardDocumentDetach(ctx, tx, d); err != nil {
					return err
				}
				detached = append(detached, d.summary())
			}
		}
		remaining := map[string]bool{}
		changed := []json.RawMessage{}
		for _, c := range next {
			for id := range cardMedia(c) {
				remaining[id] = true
			}
			var previous *deletionCardRow
			for i := range current.Cards {
				if current.Cards[i].ID == c.ID {
					previous = &current.Cards[i]
					break
				}
			}
			if previous == nil {
				return cardDeletionUnconfirmed()
			}
			if hashValue(c.Data) != hashValue(previous.Data) || hashValue(c.Media) != hashValue(previous.Media) {
				data, _ := json.Marshal(c.Data)
				media, _ := json.Marshal(c.Media)
				if err = cardDeletionWriteOne(ctx, tx, `UPDATE visual_asset_cards SET data=?,media_projects=?,revision=? WHERE owner_user_id=? AND id=? AND revision=?`, string(data), string(media), c.Revision+1, owner, c.ID, c.Revision); err != nil {
					return err
				}
				c.Revision++
				view, e := cardView(c)
				if e != nil {
					return e
				}
				changed = append(changed, view)
			}
		}
		for _, c := range current.Cards {
			if selected[c.ID] {
				if err = cardDeletionWriteOne(ctx, tx, `DELETE FROM visual_asset_cards WHERE owner_user_id=? AND id=? AND revision=?`, owner, c.ID, c.Revision); err != nil {
					return err
				}
				var count int
				if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, c.ID).Scan(&count); err != nil {
					return err
				}
				if count != 0 {
					return cardDeletionUnconfirmed()
				}
			}
		}
		// A late/ignored retained-card mutation must roll back the whole deletion.
		for _, c := range next {
			var data, media string
			var rev int64
			if err = tx.QueryRowContext(ctx, `SELECT CAST(data AS TEXT),CAST(media_projects AS TEXT),revision FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, c.ID).Scan(&data, &media, &rev); err != nil {
				return err
			}
			expected := c.Revision
			for _, old := range current.Cards {
				if old.ID == c.ID && (hashValue(old.Data) != hashValue(c.Data) || hashValue(old.Media) != hashValue(c.Media)) {
					expected++
				}
			}
			if rev != expected {
				return cardDeletionUnconfirmed()
			}
			var d map[string]any
			var m map[string]*string
			if decodeDeletion(data, &d) != nil || decodeDeletion(media, &m) != nil || hashValue(d) != hashValue(c.Data) || hashValue(m) != hashValue(c.Media) {
				return cardDeletionUnconfirmed()
			}
		}
		for _, p := range prepared {
			if err = s.Projects.References.Record(ctx, tx, p.Value, p.Revision, p.Deleted); err != nil {
				return err
			}
		}
		frozen, err := cardFrozenMedia(ctx, tx, owner)
		if err != nil {
			return err
		}
		deletedRaw, _ := json.Marshal(in.Cards)
		changedRaw, _ := json.Marshal(changed)
		detachedRaw, _ := json.Marshal(detached)
		refsRaw, _ := json.Marshal(refs)
		if err = cardDeletionWriteOne(ctx, tx, `INSERT INTO visual_card_cleanups(owner_user_id,request_id,fingerprint,deleted_card_ids,changed_cards,detached_documents,reference_request_ids) VALUES(?,?,?,?,?,?,?)`, owner, in.Request, fp, string(deletedRaw), string(changedRaw), string(detachedRaw), string(refsRaw)); err != nil {
			return err
		}
		expectedFiles := map[string]string{}
		if in.DeleteFiles {
			ids := []string{}
			for id := range chosen.Assets {
				ids = append(ids, id)
			}
			slices.Sort(ids)
			for _, id := range ids {
				revision, previewed := in.FileRevisions[id]
				if !previewed {
					revision = -1
				}
				reason := ""
				switch {
				case remaining[id]:
					reason = "其他卡片仍在使用"
				case frozen[id]:
					reason = "项目、任务或历史记录仍在使用"
				case !previewed:
					reason = "文件未完成预览，请在素材库中核对"
				}
				state := "pending"
				if reason != "" {
					state = "skipped"
				}
				data := metadata[id]
				if data == nil {
					data = map[string]any{}
				}
				data["reason"] = reason
				b, _ := json.Marshal(data)
				expectedFiles[id] = hashValue([]any{revision, state, data})
				if err = cardDeletionWriteOne(ctx, tx, `INSERT INTO visual_card_cleanup_files(owner_user_id,request_id,asset_id,revision,status,data) VALUES(?,?,?,?,?,?)`, owner, in.Request, id, revision, state, string(b)); err != nil {
					return err
				}
			}
		}
		snap, err := readCleanup(ctx, tx, owner, in.Request)
		if err != nil {
			return err
		}
		if hashValue(snap.Out.DeletedCards) != hashValue(in.Cards) || hashValue(snap.Out.ChangedCards) != hashValue(changed) || hashValue(snap.Out.Detached) != hashValue(detached) {
			return cardDeletionUnconfirmed()
		}
		if hashValue(snap.References) != hashValue(refs) || snap.Out.PendingReferences != len(refs) || len(snap.Out.Files) != len(expectedFiles) {
			return cardDeletionUnconfirmed()
		}
		for _, f := range snap.Out.Files {
			var data map[string]any
			if decodeDeletion(snap.Data[f.ID], &data) != nil || expectedFiles[f.ID] != hashValue([]any{f.Revision, f.Status, data}) {
				return cardDeletionUnconfirmed()
			}
		}
		var stored string
		if err = tx.QueryRowContext(ctx, `SELECT fingerprint FROM visual_card_cleanups WHERE owner_user_id=? AND request_id=?`, owner, in.Request).Scan(&stored); err != nil {
			return err
		}
		if stored != fp {
			return cardDeletionUnconfirmed()
		}
		return fresh(ctx)
	})
	if e != nil {
		var unknown *sqlite.CommitError
		if !errors.As(e, &unknown) {
			s.abortPrepared(prepared)
		}
		return zero, e
	}
	if committedElsewhere {
		s.abortPrepared(prepared)
	}
	// Source commit precedes reference delivery and file removal. Failure here
	// keeps the exact durable request pending; retrying Delete never repeats work.
	if !committedElsewhere {
		_, _ = s.Cleanup.Retry(ctx, owner, in.Request, fresh)
	}
	if e = fresh(ctx); e != nil {
		return zero, e
	}
	return s.Cleanup.Status(ctx, owner, in.Request)
}
