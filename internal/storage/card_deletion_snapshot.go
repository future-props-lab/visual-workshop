package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

type CardDeletions struct {
	Projects *Projects
	Files    interface {
		InspectVisualCardFile(context.Context, string, string, func(context.Context) error) (assets.VisualCleanupFile, error)
	}
	Cleanup *CardCleanups
}
type cardDeleteTask struct {
	ID, Project, Status string
	Result              sql.NullString
	Data, Input         string
}
type cardDeleteDocSpec struct {
	table, id, fields, kind string
	updated                 bool
}

var cardDeleteDocSpecs = []cardDeleteDocSpec{
	{"visual_canvas_documents", "project_id", "project_card_ids,nodes", "画布", true},
	{"visual_scripts", "project_id", "episodes", "剧本", false},
	{"visual_project_settings", "id", "card_id", "项目设定", false},
	{"visual_storyboards", "project_id", "shots", "分镜", false},
	{"visual_creation_links", "project_id", "scenes,objects", "创作关联", false},
	{"visual_previs_scenes", "id", "document", "场景预演", true},
}

type cardDeleteDoc struct {
	Spec               cardDeleteDocSpec
	Table              string
	Project, Title, ID string
	Revision           int64
	Before, After      map[string]any
	Count              int
}

func (d cardDeleteDoc) summary() project.DetachedDocument {
	return project.DetachedDocument{Project: d.Project, Title: d.Title, ID: d.ID, Kind: d.Spec.kind, Revision: d.Revision + 1, Count: d.Count}
}

type cardDeleteSnapshot struct {
	Cards   []deletionCardRow
	Tasks   []cardDeleteTask
	Docs    []cardDeleteDoc
	Impact  project.CardDeletionImpact
	Assets  map[string]bool
	Pending []json.RawMessage
}

func cardDeletionChanged() error {
	return fault.New(409, "visual_card_cleanup_changed", "卡片、引用或任务已变化，请重新核对清理选择")
}
func cardDeletionUnconfirmed() error {
	return fault.New(503, "visual_card_cleanup_unconfirmed", "原卡片或引用事实无法完整核对，保持保留")
}
func cardView(c deletionCardRow) (json.RawMessage, error) {
	raw, _ := json.Marshal(c.Data)
	var data map[string]any
	if decodeDeletion(string(raw), &data) != nil {
		return nil, cardDeletionUnconfirmed()
	}
	var source any
	if c.Source.Valid {
		source = c.Source.String
	}
	return cardRead(map[string]any{"id": c.ID, "revision": c.Revision, "project_id": source, "data": data, "media_projects": c.Media})
}
func cardMedia(c deletionCardRow) map[string]bool {
	ids := map[string]bool{}
	for id := range c.Media {
		ids[id] = true
	}
	for _, key := range []string{"adopted_asset_id", "parent_asset_id", "voice_asset_id"} {
		if id := fieldString(c.Data, key); id != "" {
			ids[id] = true
		}
	}
	if key := fieldString(c.Data, "model_asset_key"); strings.HasPrefix(key, "assets/project-models/") && strings.HasSuffix(key, ".glb") {
		ids[strings.TrimSuffix(strings.TrimPrefix(key, "assets/project-models/"), ".glb")] = true
	}
	for _, id := range cardStringList(c.Data["candidate_asset_ids"]) {
		ids[id] = true
	}
	return ids
}
func cardStringList(v any) []string {
	out := []string{}
	if xs, ok := v.([]any); ok {
		for _, x := range xs {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}
func cardDeleteDocs(ctx context.Context, q deletionQuery, owner string) ([]cardDeleteDoc, error) {
	out := []cardDeleteDoc{}
	for _, spec := range cardDeleteDocSpecs {
		fields := strings.Split(spec.fields, ",")
		cols := []string{"p.id", "p.title", "d." + spec.id, "d.revision"}
		for _, f := range fields {
			cols = append(cols, "CAST(d."+f+" AS TEXT)")
		}
		rows, e := q.QueryContext(ctx, "SELECT "+strings.Join(cols, ",")+" FROM "+spec.table+" d JOIN visual_workshop_projects p ON p.id=d.project_id WHERE p.owner_user_id=? ORDER BY p.id,d."+spec.id, owner)
		if e != nil {
			return nil, e
		}
		for rows.Next() {
			d := cardDeleteDoc{Spec: spec, Table: spec.table, Before: map[string]any{}}
			raw := make([]sql.NullString, len(fields))
			args := []any{&d.Project, &d.Title, &d.ID, &d.Revision}
			for i := range raw {
				args = append(args, &raw[i])
			}
			if e = rows.Scan(args...); e != nil {
				break
			}
			for i, f := range fields {
				var v any
				if raw[i].Valid {
					if f == "card_id" {
						v = raw[i].String
					} else if e = decodeDeletion(raw[i].String, &v); e != nil {
						break
					}
				}
				d.Before[f] = v
			}
			if e != nil {
				break
			}
			out = append(out, d)
		}
		re := rows.Err()
		rows.Close()
		if e != nil {
			return nil, e
		}
		if re != nil {
			return nil, re
		}
	}
	return out, nil
}
func cardDeleteSnapshotAt(ctx context.Context, q deletionQuery, owner string, in project.CardSelection, ignore map[string]bool) (out cardDeleteSnapshot, err error) {
	out.Assets = map[string]bool{}
	out.Cards = []deletionCardRow{}
	out.Tasks = []cardDeleteTask{}
	out.Pending = []json.RawMessage{}
	out.Impact = project.CardDeletionImpact{Cards: []project.ManagedCard{}, Files: []assets.VisualCleanupFile{}, Detached: []project.DetachedDocument{}}
	rows, err := q.QueryContext(ctx, `SELECT id,project_id,revision,CAST(data AS TEXT),CAST(media_projects AS TEXT) FROM visual_asset_cards WHERE owner_user_id=? ORDER BY id`, owner)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var c deletionCardRow
		var data, media string
		if err = rows.Scan(&c.ID, &c.Source, &c.Revision, &data, &media); err != nil {
			break
		}
		if decodeDeletion(data, &c.Data) != nil || decodeDeletion(media, &c.Media) != nil || c.Data == nil || c.Media == nil {
			err = cardDeletionUnconfirmed()
			break
		}
		out.Cards = append(out.Cards, c)
	}
	re := rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	if re != nil {
		return out, re
	}
	known := map[string]bool{}
	for _, c := range out.Cards {
		known[c.ID] = true
	}
	selected := map[string]bool{}
	for _, id := range in.Cards {
		if !known[id] {
			return out, fault.New(404, "not_found", "设定卡不存在")
		}
		selected[id] = true
	}
	out.Docs, err = cardDeleteDocs(ctx, q, owner)
	if err != nil {
		return out, err
	}
	rows, err = q.QueryContext(ctx, `SELECT id,project_id,status,result_asset_id,COALESCE(CAST(request_payload AS TEXT),'null'),COALESCE(CAST(input_revision AS TEXT),'null') FROM visual_generation_tasks WHERE owner_user_id=? ORDER BY id`, owner)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var t cardDeleteTask
		if err = rows.Scan(&t.ID, &t.Project, &t.Status, &t.Result, &t.Data, &t.Input); err != nil {
			break
		}
		out.Tasks = append(out.Tasks, t)
	}
	re = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	if re != nil {
		return out, re
	}
	blockedProjects := map[string]string{}
	for _, t := range out.Tasks {
		if !slices.Contains([]string{"completed", "failed", "cancelled"}, t.Status) {
			blockedProjects[t.Project] = "关联项目仍有运行中或结果未知的任务，请先核对"
		}
	}
	for _, spec := range []struct{ sql, reason string }{
		{`SELECT project_id FROM visual_generation_batches WHERE owner_user_id=? AND status NOT IN ('completed','failed','cancelled')`, "关联项目仍有未确认的批次"},
		{`SELECT t.project_id FROM visual_generation_dispatches d JOIN visual_generation_tasks t ON t.id=d.task_id WHERE t.owner_user_id=? AND d.remote_output_sha256 IS NOT NULL`, "关联项目生成结果正在结算"},
		{`SELECT project_id FROM visual_segment_handoffs WHERE owner_user_id=? AND state NOT IN ('published','aborted')`, "关联画布正在接收分段"},
		{`SELECT project_id FROM visual_generation_decisions WHERE owner_user_id=? AND state NOT IN ('active','aborted')`, "关联项目的生成决定尚未确认"},
		{`SELECT project_id FROM visual_acceptance_runs WHERE owner_user_id=? AND status NOT IN ('completed','failed','cancelled')`, "关联项目验收任务尚未确认"},
	} {
		rs, e := q.QueryContext(ctx, spec.sql, owner)
		if e != nil {
			return out, e
		}
		for rs.Next() {
			var id string
			if e = rs.Scan(&id); e != nil {
				break
			}
			blockedProjects[id] = spec.reason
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
	blockedCards := map[string]bool{}
	rows, err = q.QueryContext(ctx, `SELECT request_id,state,CAST(change AS TEXT) FROM visual_canvas_reference_mutations WHERE owner_user_id=? AND state NOT IN ('delivered','aborted') ORDER BY request_id`, owner)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var id, state, raw string
		if err = rows.Scan(&id, &state, &raw); err != nil {
			break
		}
		if ignore[id] {
			continue
		}
		var shape struct {
			Kind string `json:"resource_kind"`
			ID   string `json:"resource_id"`
		}
		if json.Unmarshal([]byte(raw), &shape) != nil || shape.Kind == "" || shape.ID == "" {
			err = cardDeletionUnconfirmed()
			break
		}
		fact, _ := json.Marshal([]string{id, state, raw})
		out.Pending = append(out.Pending, fact)
		if shape.Kind == "canvas" {
			blockedProjects[shape.ID] = "关联画布的引用变更尚未确认"
		}
		if shape.Kind == "card" {
			blockedCards[shape.ID] = true
		}
	}
	re = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	if re != nil {
		return out, re
	}
	uses := map[string][]project.CardUse{}
	for _, d := range out.Docs {
		walkCardReferences(d.Before, "", func(id, path string) {
			uses[id] = append(uses[id], project.CardUse{Project: d.Project, Title: d.Title, Location: d.Spec.kind + " · " + path})
		})
	}
	related := map[string]bool{}
	for id := range selected {
		related[id] = true
	}
	for {
		n := len(related)
		for _, c := range out.Cards {
			p := fieldString(c.Data, "parent_id")
			if related[c.ID] && known[p] {
				related[p] = true
			}
			if related[p] {
				related[c.ID] = true
			}
		}
		if n == len(related) {
			break
		}
	}
	for _, c := range out.Cards {
		if !related[c.ID] {
			continue
		}
		view, e := cardView(c)
		if e != nil {
			return out, e
		}
		us := uses[c.ID]
		if us == nil {
			us = []project.CardUse{}
		}
		item := project.ManagedCard{Card: view, InScope: selected[c.ID], Uses: us}
		running := false
		for _, id := range cardStringList(c.Data["candidate_task_ids"]) {
			found := false
			for _, t := range out.Tasks {
				if t.ID == id {
					found = true
					if !slices.Contains([]string{"completed", "failed", "cancelled"}, t.Status) {
						running = true
					}
				}
			}
			if !found {
				running = true
			}
		}
		reason := ""
		for _, u := range us {
			if why := blockedProjects[u.Project]; why != "" {
				reason = why
				break
			}
		}
		archived, _ := c.Data["archived"].(bool)
		item.CanForce = archived && len(us) > 0 && !running && reason == "" && !blockedCards[c.ID]
		switch {
		case !archived:
			item.Blocked = "请先归档卡片"
		case running:
			item.Blocked = "候选任务运行中或结果未知，请先核对"
		case blockedCards[c.ID]:
			item.Blocked = "设定卡的引用变更尚未确认"
		case reason != "":
			item.Blocked = reason
		case len(us) > 0 && !in.Force:
			item.Blocked = "仍被项目使用，请先解除引用"
		}
		out.Impact.Cards = append(out.Impact.Cards, item)
		if selected[c.ID] {
			for id := range cardMedia(c) {
				out.Assets[id] = true
			}
			for _, task := range cardStringList(c.Data["candidate_task_ids"]) {
				for _, t := range out.Tasks {
					if t.ID == task && t.Result.Valid && t.Result.String != "" {
						out.Assets[t.Result.String] = true
					}
				}
			}
		}
	}
	if in.Force {
		for i := range out.Docs {
			d := &out.Docs[i]
			walkCardReferences(d.Before, "", func(id, _ string) {
				if selected[id] {
					d.Count++
				}
			})
			if d.Count > 0 {
				d.After = detachCardFields(d.Before, selected).(map[string]any)
				if d.Spec.table == "visual_creation_links" {
					for _, f := range strings.Split(d.Spec.fields, ",") {
						items, _ := d.Before[f].([]any)
						kept := []any{}
						for _, item := range items {
							m, _ := item.(map[string]any)
							if !selected[fieldString(m, "card_id")] {
								kept = append(kept, item)
							}
						}
						d.After[f] = kept
					}
				}
				out.Impact.Detached = append(out.Impact.Detached, d.summary())
			}
		}
	}
	ids := slices.Clone(in.Cards)
	slices.Sort(ids)
	out.Impact.Confirmation = hashValue([]any{owner, ids, in.Force, out.Cards, out.Tasks, out.Docs, out.Pending, out.Impact.Cards})
	return out, nil
}
func (s *CardDeletions) snapshot(ctx context.Context, owner string, in project.CardSelection) (out cardDeleteSnapshot, err error) {
	if !project.ValidCardSelection(in.Cards) {
		return out, fault.New(422, "validation_error", "需要有效的卡片选择")
	}
	tx, e := s.Projects.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	out, e = cardDeleteSnapshotAt(ctx, tx, owner, in, nil)
	if e != nil {
		return out, e
	}
	return out, tx.Commit()
}
func (s *CardDeletions) Impact(ctx context.Context, owner string, in project.CardSelection, fresh func(context.Context) error) (project.CardDeletionImpact, error) {
	if fresh == nil {
		return project.CardDeletionImpact{}, cardDeletionUnconfirmed()
	}
	if e := fresh(ctx); e != nil {
		return project.CardDeletionImpact{}, e
	}
	snap, e := s.snapshot(ctx, owner, in)
	if e != nil {
		return snap.Impact, e
	}
	remaining := map[string]bool{}
	for _, c := range snap.Cards {
		if !slices.Contains(in.Cards, c.ID) {
			for id := range cardMedia(c) {
				remaining[id] = true
			}
		}
	}
	frozen, e := cardFrozenMedia(ctx, s.Projects.db, owner)
	if e != nil {
		return snap.Impact, e
	}
	ids := []string{}
	for id := range snap.Assets {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if s.Files == nil {
			snap.Impact.Files = []assets.VisualCleanupFile{}
			snap.Impact.FilesError = "文件清理预览暂不可用，可仅删除卡片"
			break
		}
		file, e := s.Files.InspectVisualCardFile(ctx, owner, id, fresh)
		if e != nil {
			if err := fresh(ctx); err != nil {
				return snap.Impact, err
			}
			snap.Impact.Files = []assets.VisualCleanupFile{}
			snap.Impact.FilesError = "文件清理预览暂不可用，可仅删除卡片"
			break
		}
		if remaining[id] {
			file.Status = "skipped"
			file.Reason = "其他卡片仍在使用（含父卡参考图）"
		} else if frozen[id] {
			file.Status = "skipped"
			file.Reason = "项目、任务或历史记录仍在使用"
		}
		snap.Impact.Files = append(snap.Impact.Files, file)
	}
	if e = fresh(ctx); e != nil {
		return snap.Impact, e
	}
	return snap.Impact, nil
}
