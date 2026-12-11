package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

type SegmentOriginals interface {
	StageVisualSegmentFile(context.Context, string, protocol.SegmentHandoff, protocol.SegmentManifest, int, *os.File, func(context.Context) error) (assets.VisualSegmentBatch, error)
	InspectVisualSegmentBatch(context.Context, string, protocol.SegmentHandoff, func(context.Context) error) (assets.VisualSegmentBatch, error)
	SettleVisualSegmentBatch(context.Context, string, protocol.SegmentHandoff, bool, func(context.Context) error) (assets.VisualSegmentBatch, error)
}
type SegmentHandoffs struct {
	Projects *Projects
	Files    SegmentOriginals
}
type SegmentReceipt struct {
	State      string   `json:"state"`
	Project    string   `json:"project_id,omitempty"`
	Nodes      []string `json:"node_ids,omitempty"`
	AssetIDs   []string `json:"asset_ids,omitempty"`
	FilesState string   `json:"files_state,omitempty"`
}
type segmentDecision struct {
	Version       int                     `json:"version"`
	Connection    string                  `json:"connection_id"`
	SourceAccount string                  `json:"source_account_id"`
	Scope         protocol.SegmentHandoff `json:"scope"`
	Phase         string                  `json:"phase"`
	Receipt       SegmentReceipt          `json:"receipt"`
}
type segmentRow struct {
	Project, Scope, State string
	Nodes                 []entityedit.Item
	Decision              segmentDecision
}

func segmentConflict(code string) error {
	return fault.New(409, code, "目标画布、分段范围或原连接决定已变化")
}
func segmentUnconfirmed() error {
	return fault.New(503, "segment_handoff_unconfirmed", "原分段交接尚未核对，保留原任务与原件")
}
func segmentAccess(ctx context.Context, a apphost.ConnectedAccount, target *protocol.SegmentTarget) error {
	if a.Refresh == nil || a.ID == "" || a.OwnerID == "" || a.SourceAccount == "" {
		return segmentUnconfirmed()
	}
	if a.SourceApplication != "dsh-video-editor" {
		return fault.New(403, "segment_connection_scope", "连接来源不允许交接分段")
	}
	scope, e := project.DecodeSegmentConnectionScope(a.Scope)
	if e != nil {
		return e
	}
	if target != nil {
		if e = target.Validate(); e != nil {
			return e
		}
		if !scope.Allows(*target) {
			return fault.New(403, "segment_connection_scope", "目标不在明确批准的连接范围内")
		}
	}
	return a.Refresh(ctx)
}
func segmentLoad(ctx context.Context, q query, a apphost.ConnectedAccount, scope protocol.SegmentHandoff) (out segmentRow, e error) {
	var nodes string
	var raw sql.NullString
	e = q.QueryRowContext(ctx, `SELECT project_id,scope_sha256,state,CAST(nodes AS TEXT),CAST(result AS TEXT) FROM visual_segment_handoffs WHERE owner_user_id=? AND task_id=?`, a.OwnerID, scope.Task).Scan(&out.Project, &out.Scope, &out.State, &nodes, &raw)
	if e != nil {
		return out, e
	}
	digest, e := scope.Digest()
	if e != nil {
		return out, e
	}
	if digest != out.Scope || scope.Target.Project != out.Project {
		return out, segmentConflict("segment_handoff_conflict")
	}
	if !raw.Valid || json.Unmarshal([]byte(raw.String), &out.Decision) != nil || out.Decision.Version != 1 || json.Unmarshal([]byte(nodes), &out.Nodes) != nil || out.Nodes == nil {
		return out, segmentUnconfirmed()
	}
	expected, e := out.Decision.Scope.Digest()
	if e != nil || expected != digest || out.Decision.Connection != a.ID || out.Decision.SourceAccount != a.SourceAccount {
		return out, segmentUnconfirmed()
	}
	if out.State == "published" {
		r := out.Decision.Receipt
		if out.Decision.Phase != "published" || r.State != "published" || r.Project != out.Project || len(out.Nodes) < 1 || len(out.Nodes) > 100 || len(r.Nodes) != len(out.Nodes) || len(r.AssetIDs) != len(out.Nodes) {
			return out, segmentUnconfirmed()
		}
		seen := map[string]bool{}
		for i, n := range out.Nodes {
			id := fmt.Sprintf("segment-%s-%d", scope.Task[:8], i+1)
			asset := canvasItemString(n, "asset_id")
			if entityedit.ID(n) != id || r.Nodes[i] != id || r.AssetIDs[i] != asset || asset == "" || seen[asset] {
				return out, segmentUnconfirmed()
			}
			seen[asset] = true
		}
	} else if out.Decision.Phase != "staging" && out.Decision.Phase != "prepared" {
		return out, segmentUnconfirmed()
	}
	return out, nil
}
func segmentResult(row segmentRow) SegmentReceipt {
	if row.State == "published" {
		return row.Decision.Receipt
	}
	state := row.State
	if state == "prepared" && row.Decision.Phase == "staging" {
		state = "staging"
	}
	return SegmentReceipt{State: state}
}
func segmentTargetAt(ctx context.Context, q query, a apphost.ConnectedAccount, target protocol.SegmentTarget) error {
	if target.NewTitle != nil {
		var exists int
		e := q.QueryRowContext(ctx, `SELECT count(*) FROM visual_workshop_projects WHERE id=?`, target.Project).Scan(&exists)
		if e != nil {
			return e
		}
		if exists != 0 {
			return segmentConflict("segment_target_conflict")
		}
		return nil
	}
	canvas, e := loadCanvas(ctx, q, a.OwnerID, target.Project)
	if e != nil {
		return e
	}
	if canvas.Revision != *target.Expected {
		return segmentConflict("segment_target_changed")
	}
	return nil
}
func (s *SegmentHandoffs) Targets(ctx context.Context, a apphost.ConnectedAccount) ([]map[string]any, error) {
	if e := segmentAccess(ctx, a, nil); e != nil {
		return nil, e
	}
	scope, _ := project.DecodeSegmentConnectionScope(a.Scope)
	out := []map[string]any{}
	for _, id := range scope.Projects {
		p, e := s.Projects.Get(ctx, a.OwnerID, id)
		if e != nil {
			var f *fault.Error
			if errors.As(e, &f) && f.Status == 404 {
				continue
			}
			return nil, e
		}
		c, e := s.Projects.Canvas(ctx, a.OwnerID, id)
		if e != nil {
			return nil, e
		}
		out = append(out, map[string]any{"project_id": p.ID, "title": p.Title, "revision": c.Revision})
	}
	return out, a.Refresh(ctx)
}
func (s *SegmentHandoffs) Target(ctx context.Context, a apphost.ConnectedAccount, id string) (map[string]any, error) {
	zero := int64(0)
	target := protocol.SegmentTarget{Project: id, Expected: &zero}
	if e := segmentAccess(ctx, a, &target); e != nil {
		return nil, e
	}
	c, e := s.Projects.Canvas(ctx, a.OwnerID, id)
	if e != nil {
		return nil, e
	}
	return map[string]any{"project_id": id, "revision": c.Revision}, a.Refresh(ctx)
}
func (s *SegmentHandoffs) Status(ctx context.Context, a apphost.ConnectedAccount, scope protocol.SegmentHandoff) (SegmentReceipt, error) {
	if e := scope.Validate(); e != nil {
		return SegmentReceipt{}, e
	}
	if e := segmentAccess(ctx, a, &scope.Target); e != nil {
		return SegmentReceipt{}, e
	}
	row, e := segmentLoad(ctx, s.Projects.db, a, scope)
	if e == sql.ErrNoRows {
		return SegmentReceipt{}, fault.New(404, "segment_handoff_missing", "交接回执不存在")
	}
	if e != nil {
		return SegmentReceipt{}, e
	}
	out := segmentResult(row)
	if row.State != "published" && row.State != "aborted" {
		if row.Decision.Phase == "prepared" {
			for _, n := range row.Nodes {
				out.AssetIDs = append(out.AssetIDs, canvasItemString(n, "asset_id"))
			}
		}
		if s.Files != nil {
			batch, err := s.Files.InspectVisualSegmentBatch(ctx, a.OwnerID, scope, a.Refresh)
			if err == nil {
				out.FilesState = batch.State
				if batch.State == "sealed" || batch.State == "published" {
					out.AssetIDs = []string{}
					for _, item := range batch.Items {
						out.AssetIDs = append(out.AssetIDs, item.Asset.ID)
					}
				}
			} else if errors.Is(err, sql.ErrNoRows) {
				out.FilesState = "missing"
			} else {
				out.FilesState = "unconfirmed"
			}
		}
	}
	return out, a.Refresh(ctx)
}
func (s *SegmentHandoffs) stageAdmission(ctx context.Context, a apphost.ConnectedAccount, scope protocol.SegmentHandoff) error {
	return sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		if e := segmentAccess(ctx, a, &scope.Target); e != nil {
			return e
		}
		prior, e := segmentLoad(ctx, tx, a, scope)
		if e == nil {
			if prior.State != "prepared" || prior.Decision.Phase != "staging" {
				return segmentConflict("segment_handoff_decided")
			}
			return nil
		}
		if e != sql.ErrNoRows {
			return e
		}
		if e = segmentTargetAt(ctx, tx, a, scope.Target); e != nil {
			return e
		}
		if e = canvasAdmission(ctx, tx, a.OwnerID, scope.Target.Project); e != nil {
			return e
		}
		digest, e := scope.Digest()
		if e != nil {
			return e
		}
		d := segmentDecision{Version: 1, Connection: a.ID, SourceAccount: a.SourceAccount, Scope: scope, Phase: "staging"}
		raw, _ := json.Marshal(d)
		if e = canvasWriteOne(ctx, tx, `INSERT INTO visual_segment_handoffs(owner_user_id,task_id,project_id,scope_sha256,state,nodes,result,created_at) VALUES(?,?,?,?,'prepared','[]',?,?)`, a.OwnerID, scope.Task, scope.Target.Project, digest, string(raw), stamp()); e != nil {
			return e
		}
		_, e = segmentLoad(ctx, tx, a, scope)
		if e != nil {
			return e
		}
		return a.Refresh(ctx)
	})
}
func (s *SegmentHandoffs) Stage(ctx context.Context, a apphost.ConnectedAccount, scope protocol.SegmentHandoff, manifest protocol.SegmentManifest, ordinal int, file *os.File) (assets.VisualSegmentBatch, error) {
	if s.Files == nil {
		return assets.VisualSegmentBatch{}, segmentUnconfirmed()
	}
	if e := scope.Validate(); e != nil {
		return assets.VisualSegmentBatch{}, e
	}
	digest, e := manifest.Digest()
	if e != nil {
		return assets.VisualSegmentBatch{}, e
	}
	if digest != scope.ManifestSHA {
		return assets.VisualSegmentBatch{}, segmentConflict("segment_handoff_conflict")
	}
	if e = scope.ValidateManifest(manifest); e != nil {
		return assets.VisualSegmentBatch{}, e
	}
	if ordinal < 0 || ordinal >= len(manifest.Files) {
		return assets.VisualSegmentBatch{}, fault.New(422, "segment_handoff_invalid", "分段序号无效")
	}

	if e = s.stageAdmission(ctx, a, scope); e != nil {
		return assets.VisualSegmentBatch{}, e
	}
	fresh := func(ctx context.Context) error {
		if e := segmentAccess(ctx, a, &scope.Target); e != nil {
			return e
		}
		row, e := segmentLoad(ctx, s.Projects.db, a, scope)
		if e != nil {
			return e
		}
		if row.State != "prepared" || row.Decision.Phase != "staging" {
			return segmentConflict("segment_handoff_decided")
		}
		return nil
	}
	return s.Files.StageVisualSegmentFile(ctx, a.OwnerID, scope, manifest, ordinal, file, fresh)
}
func (s *SegmentHandoffs) Prepare(ctx context.Context, a apphost.ConnectedAccount, scope protocol.SegmentHandoff) (SegmentReceipt, error) {
	if e := segmentAccess(ctx, a, &scope.Target); e != nil {
		return SegmentReceipt{}, e
	}
	row, e := segmentLoad(ctx, s.Projects.db, a, scope)
	if e == nil && (row.State != "prepared" || row.Decision.Phase != "staging") {
		return segmentResult(row), a.Refresh(ctx)
	}
	if e != nil && e != sql.ErrNoRows {
		return SegmentReceipt{}, e
	}
	if s.Files == nil {
		return SegmentReceipt{}, segmentUnconfirmed()
	}
	batch, e := s.Files.InspectVisualSegmentBatch(ctx, a.OwnerID, scope, a.Refresh)
	if e != nil {
		return SegmentReceipt{}, e
	}
	if batch.State != "sealed" || len(batch.Items) == 0 || len(batch.Items) != len(batch.Labels) {
		return SegmentReceipt{}, segmentUnconfirmed()
	}
	nodes := []entityedit.Item{}
	for i, item := range batch.Items {
		if item.Asset.Kind != "video" || item.Asset.MIMEType != "video/mp4" || item.Asset.ID == "" {
			return SegmentReceipt{}, segmentUnconfirmed()
		}
		n := entityedit.Item{}
		for k, v := range map[string]any{"id": fmt.Sprintf("segment-%s-%d", scope.Task[:8], i+1), "kind": "video", "title": batch.Labels[i], "position": map[string]int{"x": i * 540, "y": 0}, "asset_id": item.Asset.ID, "generation_task_id": nil} {
			canvasSet(n, k, v)
		}
		nodes = append(nodes, n)
	}
	e = sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		if e := segmentAccess(ctx, a, &scope.Target); e != nil {
			return e
		}
		prior, e := segmentLoad(ctx, tx, a, scope)
		if e == nil && (prior.State != "prepared" || prior.Decision.Phase != "staging") {
			row = prior
			return nil
		}
		if e == sql.ErrNoRows {
			return segmentUnconfirmed()
		}
		if e != nil {
			return e
		}
		if e = segmentTargetAt(ctx, tx, a, scope.Target); e != nil {
			return e
		}
		if scope.Target.NewTitle == nil {
			current, e := loadCanvas(ctx, tx, a.OwnerID, scope.Target.Project)
			if e != nil {
				return e
			}
			ids, _ := canvasNodeIDs(current.Nodes)
			for _, n := range nodes {
				if slices.Contains(ids, entityedit.ID(n)) {
					return segmentConflict("segment_target_conflict")
				}
			}
		}
		prior.Decision.Phase = "prepared"
		d, _ := json.Marshal(prior.Decision)
		raw, _ := json.Marshal(nodes)
		if e = canvasWriteOne(ctx, tx, `UPDATE visual_segment_handoffs SET nodes=?,result=? WHERE owner_user_id=? AND task_id=? AND state='prepared'`, string(raw), string(d), a.OwnerID, scope.Task); e != nil {
			return e
		}
		row, e = segmentLoad(ctx, tx, a, scope)
		if e != nil {
			return e
		}
		if hashValue(row.Nodes) != hashValue(nodes) || row.Decision.Phase != "prepared" {
			return segmentUnconfirmed()
		}
		return a.Refresh(ctx)
	})
	if e != nil {
		return SegmentReceipt{}, e
	}
	return segmentResult(row), nil
}
func (s *SegmentHandoffs) Commit(ctx context.Context, a apphost.ConnectedAccount, scope protocol.SegmentHandoff) (SegmentReceipt, error) {
	if e := segmentAccess(ctx, a, &scope.Target); e != nil {
		return SegmentReceipt{}, e
	}
	var row segmentRow
	e := sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		var e error
		row, e = segmentLoad(ctx, tx, a, scope)
		if e != nil {
			return e
		}
		if row.State == "published" {
			return nil
		}
		if row.State == "prepared" && row.Decision.Phase == "prepared" {
			if e = canvasWriteOne(ctx, tx, `UPDATE visual_segment_handoffs SET state='commit' WHERE owner_user_id=? AND task_id=? AND state='prepared'`, a.OwnerID, scope.Task); e != nil {
				return e
			}
			row.State = "commit"
		} else if row.State != "commit" {
			return segmentConflict("segment_handoff_aborted")
		}
		return a.Refresh(ctx)
	})
	if e != nil {
		return SegmentReceipt{}, e
	}
	if row.State == "published" {
		return segmentResult(row), a.Refresh(ctx)
	}
	if s.Files == nil {
		return SegmentReceipt{}, segmentUnconfirmed()
	}
	batch, e := s.Files.SettleVisualSegmentBatch(ctx, a.OwnerID, scope, true, a.Refresh)
	if e != nil {
		return SegmentReceipt{}, e
	}
	if batch.State != "published" {
		return SegmentReceipt{}, segmentUnconfirmed()
	}
	e = sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		var e error
		row, e = segmentLoad(ctx, tx, a, scope)
		if e != nil {
			return e
		}
		if row.State == "published" {
			return nil
		}
		if row.State != "commit" {
			return segmentConflict("segment_handoff_decided")
		}
		if e = segmentTargetAt(ctx, tx, a, scope.Target); e != nil {
			return e
		}
		if e = a.Refresh(ctx); e != nil {
			return e
		}
		if scope.Target.NewTitle != nil {
			now := stamp()
			if e = canvasWriteOne(ctx, tx, `INSERT INTO visual_workshop_projects(id,owner_user_id,title,kind,status,is_official,revision,created_at,updated_at) VALUES(?,?,?,'canvas','draft',0,0,?,?)`, scope.Target.Project, a.OwnerID, *scope.Target.NewTitle, now, now); e != nil {
				return e
			}
			if e = canvasWriteOne(ctx, tx, `INSERT INTO visual_canvas_documents(project_id,nodes,edges,categories,groups,project_card_ids,revision,updated_at) VALUES(?,'[]','[]','[]','[]','[]',0,?)`, scope.Target.Project, now); e != nil {
				return e
			}
		}
		current, e := loadCanvas(ctx, tx, a.OwnerID, scope.Target.Project)
		if e != nil {
			return e
		}
		var nodes []entityedit.Item
		if json.Unmarshal(current.Nodes, &nodes) != nil {
			return segmentUnconfirmed()
		}
		ids := []string{}
		for _, n := range row.Nodes {
			id := entityedit.ID(n)
			for _, old := range nodes {
				if entityedit.ID(old) == id {
					return segmentConflict("segment_target_conflict")
				}
			}
			nodes = append(nodes, n)
			ids = append(ids, id)
		}
		if len(row.Nodes) != len(batch.Items) {
			return segmentUnconfirmed()
		}
		for i, n := range row.Nodes {
			if canvasItemString(n, "asset_id") != batch.Items[i].Asset.ID {
				return segmentUnconfirmed()
			}
		}
		next := current
		next.Nodes, _ = json.Marshal(nodes)
		next.Revision++
		next.Updated = stamp()
		if e = registerCanvasUploads(ctx, tx, current, &next); e != nil {
			return e
		}
		var complete []entityedit.Item
		json.Unmarshal(next.Nodes, &complete)
		for _, n := range complete {
			if !slices.Contains(ids, entityedit.ID(n)) {
				continue
			}
			if e = canvasWriteOne(ctx, tx, `UPDATE visual_node_outputs SET source_key=? WHERE id=? AND project_id=? AND node_id=?`, "segment:"+scope.Task+":"+entityedit.ID(n), canvasItemString(n, "final_output_id"), scope.Target.Project, entityedit.ID(n)); e != nil {
				return e
			}
		}
		if e = canvasWriteOne(ctx, tx, `UPDATE visual_canvas_documents SET nodes=?,revision=?,updated_at=? WHERE project_id=? AND revision=?`, string(next.Nodes), next.Revision, next.Updated, scope.Target.Project, current.Revision); e != nil {
			return e
		}
		read, e := loadCanvas(ctx, tx, a.OwnerID, scope.Target.Project)
		if e != nil {
			return e
		}
		if hashValue(read) != hashValue(next) {
			return segmentUnconfirmed()
		}
		assetIDs := []string{}
		for _, item := range batch.Items {
			assetIDs = append(assetIDs, item.Asset.ID)
		}
		receipt := SegmentReceipt{State: "published", Project: scope.Target.Project, Nodes: ids, AssetIDs: assetIDs}
		row.Decision.Receipt = receipt
		row.Decision.Phase = "published"
		decision, _ := json.Marshal(row.Decision)
		if e = canvasWriteOne(ctx, tx, `UPDATE visual_segment_handoffs SET state='published',result=? WHERE owner_user_id=? AND task_id=? AND state='commit'`, string(decision), a.OwnerID, scope.Task); e != nil {
			return e
		}
		row, e = segmentLoad(ctx, tx, a, scope)
		if e != nil {
			return e
		}
		if row.State != "published" || hashValue(row.Decision.Receipt) != hashValue(receipt) {
			return segmentUnconfirmed()
		}
		return a.Refresh(ctx)
	})
	if e != nil {
		return SegmentReceipt{}, e
	}
	return segmentResult(row), nil
}
func (s *SegmentHandoffs) Abort(ctx context.Context, a apphost.ConnectedAccount, scope protocol.SegmentHandoff) (SegmentReceipt, error) {
	if e := segmentAccess(ctx, a, &scope.Target); e != nil {
		return SegmentReceipt{}, e
	}
	var row segmentRow
	e := sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		var e error
		row, e = segmentLoad(ctx, tx, a, scope)
		if e != nil {
			return e
		}
		if row.State == "aborted" {
			return nil
		}
		if row.State == "commit" || row.State == "published" {
			return segmentConflict("segment_handoff_decided")
		}
		if row.State != "prepared" && row.State != "aborting" {
			return segmentUnconfirmed()
		}
		if row.State != "aborting" {
			if e = canvasWriteOne(ctx, tx, `UPDATE visual_segment_handoffs SET state='aborting' WHERE owner_user_id=? AND task_id=? AND state='prepared'`, a.OwnerID, scope.Task); e != nil {
				return e
			}
			row.State = "aborting"
		}
		return a.Refresh(ctx)
	})
	if e != nil {
		return SegmentReceipt{}, e
	}
	if row.State == "aborted" {
		return segmentResult(row), nil
	}
	if s.Files == nil {
		return SegmentReceipt{}, segmentUnconfirmed()
	}
	batch, e := s.Files.SettleVisualSegmentBatch(ctx, a.OwnerID, scope, false, a.Refresh)
	if e != nil && e != sql.ErrNoRows {
		return SegmentReceipt{}, e
	}
	if e == nil && batch.State != "aborted" {
		return SegmentReceipt{}, segmentUnconfirmed()
	}
	e = sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		if e := a.Refresh(ctx); e != nil {
			return e
		}
		if e := canvasWriteOne(ctx, tx, `UPDATE visual_segment_handoffs SET state='aborted' WHERE owner_user_id=? AND task_id=? AND state='aborting'`, a.OwnerID, scope.Task); e != nil {
			return e
		}
		actual, e := segmentLoad(ctx, tx, a, scope)
		if e != nil {
			return e
		}
		if actual.State != "aborted" {
			return segmentUnconfirmed()
		}
		return a.Refresh(ctx)
	})
	if e != nil {
		return SegmentReceipt{}, e
	}
	return SegmentReceipt{State: "aborted"}, nil
}
