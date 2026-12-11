package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

type ProjectDeletion struct {
	Projects *Projects
	Files    *assets.Store
}
type deletionCardRow struct {
	ID       string
	Source   sql.NullString
	Revision int64
	Data     map[string]any
	Media    map[string]*string
}
type deletionSnapshot struct {
	Impact project.DeletionImpact
	Canvas project.Canvas
	Cards  []deletionCardRow
	Tasks  []string
}
type deletionQuery interface {
	query
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func deletionChanged() error {
	return fault.New(409, "project_deletion_changed", "关联内容已变化，请重新核对删除选择")
}
func hashValue(v any) string {
	raw, _ := json.Marshal(v)
	s := sha256.Sum256(raw)
	return hex.EncodeToString(s[:])
}
func decodeDeletion(raw string, out any) error {
	d := json.NewDecoder(bytes.NewBufferString(raw))
	d.UseNumber()
	return d.Decode(out)
}
func fieldString(m map[string]any, key string) string { s, _ := m[key].(string); return s }
func cardRefs(v any, out map[string]bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, v := range x {
			switch k {
			case "card_id", "design_card_id", "speaker_card_id", "scene_card_id":
				if s, ok := v.(string); ok {
					out[s] = true
				}
			case "project_card_ids", "card_ids", "character_card_ids", "prop_card_ids":
				if list, ok := v.([]any); ok {
					for _, e := range list {
						if s, ok := e.(string); ok {
							out[s] = true
						}
					}
				}
			case "character_bindings", "prop_bindings":
				if m, ok := v.(map[string]any); ok {
					for _, e := range m {
						if s, ok := e.(string); ok {
							out[s] = true
						}
					}
				}
			default:
				cardRefs(v, out)
			}
		}
	case []any:
		for _, v := range x {
			cardRefs(v, out)
		}
	}
}
func deletionSnapshotAt(ctx context.Context, q deletionQuery, owner, id string) (out deletionSnapshot, err error) {
	p, err := load(ctx, q, owner, id)
	if err != nil {
		return out, err
	}
	out.Canvas, err = loadCanvas(ctx, q, owner, id)
	if err != nil {
		return out, err
	}
	out.Impact = project.DeletionImpact{Revision: p.Revision, Cards: []project.DeletionCard{}}
	out.Cards = []deletionCardRow{}
	out.Tasks = []string{}
	rows, err := q.QueryContext(ctx, `SELECT id,project_id,revision,data,media_projects FROM visual_asset_cards WHERE owner_user_id=? ORDER BY id`, owner)
	if err != nil {
		return out, err
	}
	related := map[string]bool{}
	scoped := map[string]bool{}
	for rows.Next() {
		var c deletionCardRow
		var data, media string
		if err = rows.Scan(&c.ID, &c.Source, &c.Revision, &data, &media); err != nil {
			break
		}
		if decodeDeletion(data, &c.Data) != nil || decodeDeletion(media, &c.Media) != nil || c.Data == nil || c.Media == nil {
			err = deletionChanged()
			break
		}
		out.Cards = append(out.Cards, c)
		for _, v := range c.Media {
			if v != nil && *v == id {
				scoped[c.ID] = true
				related[c.ID] = true
			}
		}
	}
	e := rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	if e != nil {
		return out, e
	}
	for {
		changed := false
		for _, c := range out.Cards {
			parent := fieldString(c.Data, "parent_id")
			if related[c.ID] && parent != "" && !related[parent] {
				related[parent] = true
				changed = true
			}
			if related[parent] && !related[c.ID] {
				related[c.ID] = true
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	uses := map[string][]project.DeletionUse{}
	documents := []any{}
	for _, spec := range []struct{ table, fields string }{{"visual_canvas_documents", "project_card_ids,nodes"}, {"visual_scripts", "episodes"}, {"visual_storyboards", "shots"}, {"visual_project_settings", "card_id"}, {"visual_creation_links", "scenes,objects"}} {
		fields := []string{}
		for _, f := range bytes.Split([]byte(spec.fields), []byte(",")) {
			fields = append(fields, "d."+string(f))
		}
		query := `SELECT p.id,p.title,` + joinStrings(fields) + ` FROM ` + spec.table + ` d JOIN visual_workshop_projects p ON p.id=d.project_id WHERE p.owner_user_id=? ORDER BY p.id`
		rs, e := q.QueryContext(ctx, query, owner)
		if e != nil {
			return out, e
		}
		for rs.Next() {
			var pid, title string
			raw := make([]sql.NullString, len(fields))
			dest := []any{&pid, &title}
			for i := range raw {
				dest = append(dest, &raw[i])
			}
			if e = rs.Scan(dest...); e != nil {
				break
			}
			doc := map[string]any{}
			keys := bytes.Split([]byte(spec.fields), []byte(","))
			for i, v := range raw {
				if !v.Valid {
					continue
				}
				var value any
				if string(keys[i]) == "card_id" {
					value = v.String
				} else if decodeDeletion(v.String, &value) != nil {
					e = deletionChanged()
					break
				}
				doc[string(keys[i])] = value
			}
			if e != nil {
				break
			}
			documents = append(documents, []any{spec.table, pid, doc})
			if pid != id {
				refs := map[string]bool{}
				cardRefs(doc, refs)
				for cid := range refs {
					if related[cid] {
						found := false
						for _, u := range uses[cid] {
							if u.ID == pid {
								found = true
							}
						}
						if !found {
							uses[cid] = append(uses[cid], project.DeletionUse{ID: pid, Title: title})
						}
					}
				}
			}
		}
		re := rs.Err()
		rs.Close()
		if e != nil {
			return out, e
		}
		if re != nil {
			return out, re
		}
	}
	for _, c := range out.Cards {
		if !related[c.ID] {
			continue
		}
		data := map[string]any{}
		for k, v := range c.Data {
			data[k] = v
		}
		data["id"], data["revision"], data["media_projects"] = c.ID, c.Revision, c.Media
		if c.Source.Valid {
			data["source_project_id"] = c.Source.String
		} else {
			data["source_project_id"] = nil
		}
		used := uses[c.ID]
		if used == nil {
			used = []project.DeletionUse{}
		}
		out.Impact.Cards = append(out.Impact.Cards, project.DeletionCard{Card: data, InScope: scoped[c.ID], UsedBy: used, Originals: []project.DeletionOriginal{}})
	}
	rows, err = q.QueryContext(ctx, `SELECT id FROM visual_generation_tasks WHERE owner_user_id=? AND project_id=? ORDER BY id`, owner, id)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var task string
		if err = rows.Scan(&task); err != nil {
			break
		}
		out.Tasks = append(out.Tasks, task)
	}
	e = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	if e != nil {
		return out, e
	}
	sort.Slice(documents, func(i, j int) bool { return hashValue(documents[i]) < hashValue(documents[j]) })
	out.Impact.Confirmation = hashValue([]any{owner, id, p, out.Canvas, out.Cards, documents, out.Tasks})
	return out, nil
}
func joinStrings(xs []string) string {
	var b bytes.Buffer
	for i, s := range xs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s)
	}
	return b.String()
}
func (s *ProjectDeletion) Impact(ctx context.Context, owner, id string) (project.DeletionImpact, error) {
	tx, e := s.Projects.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return project.DeletionImpact{}, e
	}
	defer tx.Rollback()
	snap, e := deletionSnapshotAt(ctx, tx, owner, id)
	if e != nil {
		return snap.Impact, e
	}
	for i := range snap.Impact.Cards {
		item := &snap.Impact.Cards[i]
		media := item.Card["media_projects"].(map[string]*string)
		ids := []string{}
		for aid, pid := range media {
			if pid != nil && *pid == id {
				ids = append(ids, aid)
			}
		}
		sort.Strings(ids)
		for _, aid := range ids {
			o := project.DeletionOriginal{ID: aid, Kind: "unknown", URL: "/v1/files/" + aid + "/content"}
			a, e := s.Files.Describe(ctx, owner, aid)
			if e == nil {
				o.Kind, o.MIME, o.Available = a.Kind, a.MIMEType, true
			} else {
				var f *fault.Error
				if !errors.As(e, &f) || f.Status != 404 {
					return snap.Impact, e
				}
			}
			item.Originals = append(item.Originals, o)
		}
	}
	return snap.Impact, nil
}
func deletionIdle(ctx context.Context, q deletionQuery, owner, id string) error {
	checks := []string{
		`SELECT count(*) FROM visual_generation_tasks WHERE owner_user_id=? AND project_id=? AND status IN ('queued','processing','running','cancelling','awaiting_result','unknown')`,
		`SELECT count(*) FROM visual_generation_batches WHERE owner_user_id=? AND project_id=? AND status IN ('queued','processing')`,
		`SELECT count(*) FROM visual_acceptance_runs WHERE owner_user_id=? AND project_id=? AND status IN ('queued','processing')`,
		`SELECT count(*) FROM visual_generation_dispatches d JOIN visual_generation_tasks t ON t.id=d.task_id WHERE t.owner_user_id=? AND t.project_id=? AND d.remote_output_sha256 IS NOT NULL`,
		`SELECT count(*) FROM visual_generation_decisions WHERE owner_user_id=? AND project_id=? AND state IN ('preparing','activate','abort')`,
		`SELECT count(*) FROM visual_segment_handoffs WHERE owner_user_id=? AND project_id=? AND state NOT IN ('published','aborted')`,
	}
	for _, sql := range checks {
		var n int
		if e := q.QueryRowContext(ctx, sql, owner, id).Scan(&n); e != nil {
			return e
		}
		if n > 0 {
			return fault.New(409, "project_tasks_pending", "项目仍有任务或结果正在确认")
		}
	}
	return nil
}
func deletionCards(snap deletionSnapshot, in project.DeletionInput, projectID string) ([]deletionCardRow, []string, error) {
	deleting := map[string]bool{}
	scope := map[string]project.DeletionCard{}
	for _, c := range snap.Impact.Cards {
		scope[fieldString(c.Card, "id")] = c
	}
	for _, id := range in.DeleteCards {
		c, ok := scope[id]
		if !ok || !c.InScope || len(c.UsedBy) > 0 || deleting[id] {
			return nil, nil, deletionChanged()
		}
		deleting[id] = true
	}
	if len(deleting) > 500 || len(in.Replacements) > 500 {
		return nil, nil, deletionChanged()
	}
	all := map[string]deletionCardRow{}
	for _, c := range snap.Cards {
		data, _ := json.Marshal(c.Data)
		media, _ := json.Marshal(c.Media)
		c.Data = nil
		c.Media = nil
		if decodeDeletion(string(data), &c.Data) != nil || decodeDeletion(string(media), &c.Media) != nil {
			return nil, nil, deletionChanged()
		}
		all[c.ID] = c
	}
	needed := map[string]bool{}
	for _, c := range snap.Cards {
		if !deleting[c.ID] && deleting[fieldString(c.Data, "parent_id")] {
			needed[fieldString(c.Data, "parent_id")] = true
		}
	}
	if len(needed) != len(in.Replacements) {
		return nil, nil, fault.New(409, "project_deletion_changed", "请为保留变体选择新主卡")
	}
	for old, newID := range in.Replacements {
		c, ok := all[newID]
		adopted := fieldString(c.Data, "adopted_asset_id")
		_, hasMedia := c.Media[adopted]
		if !needed[old] || !ok || deleting[newID] || fieldString(c.Data, "parent_id") != old || c.Data["archived"] == true || adopted == "" || !hasMedia || fieldString(c.Data, "kind") != fieldString(all[old].Data, "kind") {
			return nil, nil, deletionChanged()
		}
		c.Data["parent_id"], c.Data["parent_asset_id"] = nil, nil
		all[newID] = c
		for id, row := range all {
			if !deleting[id] && fieldString(row.Data, "parent_id") == old {
				row.Data["parent_id"], row.Data["parent_asset_id"] = newID, adopted
				row.Media[adopted] = c.Media[adopted]
				all[id] = row
			}
		}
		for id, row := range all {
			if id != newID && fieldString(row.Data, "parent_id") != newID {
				continue
			}
			used := map[string]bool{}
			for _, k := range []string{"adopted_asset_id", "parent_asset_id", "voice_asset_id"} {
				if a := fieldString(row.Data, k); a != "" {
					used[a] = true
				}
			}
			if m := fieldString(row.Data, "model_asset_key"); strings.HasPrefix(m, "assets/project-models/") && strings.HasSuffix(m, ".glb") {
				used[strings.TrimSuffix(strings.TrimPrefix(m, "assets/project-models/"), ".glb")] = true
			}
			if list, ok := row.Data["candidate_asset_ids"].([]any); ok {
				for _, v := range list {
					if a, ok := v.(string); ok {
						used[a] = true
					}
				}
			}
			for a := range row.Media {
				if !used[a] {
					delete(row.Media, a)
				}
			}
			all[id] = row
		}
	}
	retainedSet := map[string]bool{}
	out := []deletionCardRow{}
	for _, original := range snap.Cards {
		if deleting[original.ID] {
			continue
		}
		c := all[original.ID]
		seen := map[string]bool{c.ID: true}
		parent := fieldString(c.Data, "parent_id")
		if _, relevant := scope[c.ID]; !relevant {
			parent = ""
		}
		for parent != "" {
			p, ok := all[parent]
			if !ok || deleting[parent] || seen[parent] {
				return nil, nil, deletionChanged()
			}
			seen[parent] = true
			parent = fieldString(p.Data, "parent_id")
		}
		for aid, pid := range c.Media {
			if pid != nil && *pid == projectID {
				retainedSet[aid] = true
				c.Media[aid] = nil
			}
		}
		if c.Source.Valid && c.Source.String == projectID {
			c.Source = sql.NullString{}
			c.Data["source"] = nil
		}
		if tasks, ok := c.Data["candidate_task_ids"].([]any); ok {
			keep := []any{}
			for _, v := range tasks {
				s, _ := v.(string)
				if !slices.Contains(snap.Tasks, s) {
					keep = append(keep, v)
				}
			}
			c.Data["candidate_task_ids"] = keep
		}
		out = append(out, c)
	}
	retained := []string{}
	for id := range retainedSet {
		retained = append(retained, id)
	}
	sort.Strings(retained)
	if len(retained) > 10000 {
		return nil, nil, deletionChanged()
	}
	return out, retained, nil
}
func (s *ProjectDeletion) finish(ctx context.Context, owner, id string) error {
	var request, raw, state string
	var revision int64
	e := s.Projects.db.QueryRowContext(ctx, `SELECT reference_request,retained_assets,canvas_revision,state FROM visual_native_project_removals WHERE owner_user_id=? AND project_id=?`, owner, id).Scan(&request, &raw, &revision, &state)
	if e != nil {
		return e
	}
	if state == "done" {
		return nil
	}
	var retained []string
	if json.Unmarshal([]byte(raw), &retained) != nil || retained == nil {
		return deletionChanged()
	}
	if e = s.Projects.References.Deliver(ctx, owner, request); e != nil {
		return e
	}
	if e = s.Files.FinalizeVisualProjectRemoval(ctx, owner, id, revision+1, retained); e != nil {
		return e
	}
	_, e = s.Projects.db.ExecContext(ctx, `UPDATE visual_native_project_removals SET state='done' WHERE owner_user_id=? AND project_id=? AND state='committed'`, owner, id)
	return e
}
func (s *ProjectDeletion) Delete(ctx context.Context, owner, id string, expected int64, in project.DeletionInput, fresh func(context.Context) error) error {
	if expected < 0 || len(in.Confirmation) != 64 || fresh == nil {
		return fault.New(422, "validation_error", "需要删除预览和项目版本")
	}
	if e := fresh(ctx); e != nil {
		return e
	}
	choice := hashValue(in)
	var priorConfirm, priorChoice string
	var priorRevision int64
	e := s.Projects.db.QueryRowContext(ctx, `SELECT confirmation,choice_sha256,expected_revision FROM visual_native_project_removals WHERE owner_user_id=? AND project_id=?`, owner, id).Scan(&priorConfirm, &priorChoice, &priorRevision)
	if e == nil {
		if priorConfirm != in.Confirmation || priorChoice != choice || priorRevision != expected {
			return deletionChanged()
		}
		return s.finish(ctx, owner, id)
	}
	if e != sql.ErrNoRows {
		return e
	}
	snap, e := deletionSnapshotAt(ctx, s.Projects.db, owner, id)
	if e != nil {
		return e
	}
	if snap.Impact.Revision != expected {
		return fault.Revision(expected, snap.Impact.Revision, snap.Impact)
	}
	if snap.Impact.Confirmation != in.Confirmation {
		return deletionChanged()
	}
	_, retained, e := deletionCards(snap, in, id)
	if e != nil {
		return e
	}
	if e = deletionIdle(ctx, s.Projects.db, owner, id); e != nil {
		return e
	}
	prepared, e := s.Projects.References.Prepare(ctx, owner, assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "canvas", ResourceID: id, Expected: snap.Canvas.Revision, Assets: []string{}})
	if e != nil {
		return e
	}
	if e = s.Files.CheckVisualProjectRemoval(ctx, owner, id); e != nil {
		s.Projects.abort(prepared)
		return e
	}
	e = sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		current, e := deletionSnapshotAt(ctx, tx, owner, id)
		if e != nil {
			return e
		}
		if current.Impact.Confirmation != in.Confirmation || current.Impact.Revision != expected {
			return deletionChanged()
		}
		if e = deletionIdle(ctx, tx, owner, id); e != nil {
			return e
		}
		cards, again, e := deletionCards(current, in, id)
		if e != nil {
			return e
		}
		if !slices.Equal(again, retained) {
			return deletionChanged()
		}
		if e = fresh(ctx); e != nil {
			return e
		}
		originals := map[string]deletionCardRow{}
		for _, c := range current.Cards {
			originals[c.ID] = c
		}
		kept := map[string]bool{}
		for _, c := range cards {
			kept[c.ID] = true
			o := originals[c.ID]
			if o.Source == c.Source && hashValue(o.Data) == hashValue(c.Data) && hashValue(o.Media) == hashValue(c.Media) {
				continue
			}
			data, _ := json.Marshal(c.Data)
			media, _ := json.Marshal(c.Media)
			var source any
			if c.Source.Valid {
				source = c.Source.String
			}
			if _, e = tx.ExecContext(ctx, `UPDATE visual_asset_cards SET project_id=?,data=?,media_projects=?,revision=revision+1 WHERE owner_user_id=? AND id=? AND revision=?`, source, string(data), string(media), owner, c.ID, c.Revision); e != nil {
				return e
			}
		}
		for _, c := range current.Cards {
			if !kept[c.ID] {
				if _, e = tx.ExecContext(ctx, `DELETE FROM visual_asset_cards WHERE owner_user_id=? AND id=? AND revision=?`, owner, c.ID, c.Revision); e != nil {
					return e
				}
			}
		}
		for _, table := range []string{"visual_node_acceptance_bindings", "visual_acceptance_repair_drafts", "visual_acceptance_runs", "visual_acceptance_asset_references", "visual_acceptance_standard_versions", "visual_acceptance_standards"} {
			if _, e = tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE project_id=?`, id); e != nil {
				return e
			}
		}
		removed, e := tx.ExecContext(ctx, `DELETE FROM visual_workshop_projects WHERE owner_user_id=? AND id=? AND revision=?`, owner, id, expected)
		if e != nil {
			return e
		}
		if n, e := removed.RowsAffected(); e != nil {
			return e
		} else if n != 1 {
			return deletionChanged()
		}
		// Native planning/operation receipts remain inert; retaining them prevents a
		// stale create/upload request from manufacturing a replacement project.
		if e = s.Projects.References.Record(ctx, tx, prepared, current.Canvas.Revision+1, true); e != nil {
			return e
		}
		raw, _ := json.Marshal(retained)
		_, e = tx.ExecContext(ctx, `INSERT INTO visual_native_project_removals VALUES(?,?,?,?,?,?,?,?,'committed')`, owner, id, in.Confirmation, expected, current.Canvas.Revision, prepared.RequestID, string(raw), choice)
		return e
	})
	if e != nil {
		var unknown *sqlite.CommitError
		if !errors.As(e, &unknown) {
			s.Projects.abort(prepared)
		}
		return e
	}
	if e = s.finish(ctx, owner, id); e != nil {
		return fault.New(503, "project_deletion_committed_pending", "项目已删除，素材清理正在确认")
	}
	return nil
}
func (s *ProjectDeletion) Recover(ctx context.Context) error {
	rows, e := s.Projects.db.QueryContext(ctx, `SELECT owner_user_id,project_id FROM visual_native_project_removals WHERE state='committed' ORDER BY owner_user_id,project_id`)
	if e != nil {
		return e
	}
	pairs := [][2]string{}
	for rows.Next() {
		var p [2]string
		if e = rows.Scan(&p[0], &p[1]); e != nil {
			break
		}
		pairs = append(pairs, p)
	}
	re := rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	if re != nil {
		return re
	}
	for _, p := range pairs {
		if e = s.finish(ctx, p[0], p[1]); e != nil {
			return fmt.Errorf("项目删除回执待恢复: %w", e)
		}
	}
	return nil
}
