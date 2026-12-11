package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationresult"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

type generationOutputPreparation struct {
	current, candidate           project.Canvas
	nodes                        []entityedit.Item
	node                         entityedit.Item
	visible                      bool
	boundNode                    any
	taskRevision                 int64
	inputSnapshot, inputRevision json.RawMessage
	history, required            []string
	expected                     []project.CanvasAsset
	change                       assets.ReferenceChange
}

func (s *GenerationResults) prepareGenerationOutput(ctx context.Context, job generation.Job, req generationresult.Request, published generationresult.Published) (p generationOutputPreparation, err error) {
	tx, err := s.Intakes.projects.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	p.current, err = loadCanvas(ctx, tx, req.Owner, req.Project)
	if err != nil {
		return p, err
	}
	p.candidate = p.current
	if err = canvasAdmission(ctx, tx, req.Owner, req.Project); err != nil {
		return p, err
	}
	var state, payload, revision string
	var bound sql.NullString
	if err = tx.QueryRowContext(ctx, `SELECT status,revision,canvas_node_id,request_payload,input_revision FROM visual_generation_tasks WHERE id=? AND owner_user_id=?`, req.TaskID, req.Owner).Scan(&state, &p.taskRevision, &bound, &payload, &revision); err != nil {
		return p, err
	}
	if state != "processing" {
		return p, intakeConflict()
	}
	p.boundNode = nil
	if bound.Valid {
		p.boundNode = bound.String
	}
	p.inputRevision = json.RawMessage(revision)
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(payload), &fields) != nil {
		return p, intakeConflict()
	}
	p.inputSnapshot = fields["input_snapshot"]
	if len(p.inputSnapshot) == 0 {
		p.inputSnapshot = json.RawMessage(`[]`)
	}
	if err = json.Unmarshal(p.current.Nodes, &p.nodes); err != nil {
		return p, err
	}
	if !bound.Valid {
		p.node, err = project.NewGenerationOutputNode(p.nodes, req.Kind, published.Asset.DisplayName, req.TaskID)
		if err != nil {
			return p, err
		}
		p.nodes = append(p.nodes, p.node)
		p.visible = true
		p.boundNode = entityedit.ID(p.node)
	} else {
		for _, node := range p.nodes {
			if entityedit.ID(node) == bound.String && canvasItemString(node, "kind") == req.Kind {
				p.node = node
				break
			}
		}
		// A later task or a later restored/uploaded output owns the visible node.
		// Preserve this result in the history without overwriting that edit.
		if p.node != nil {
			p.visible = canvasItemString(p.node, "generation_task_id") == req.TaskID
			if final := canvasItemString(p.node, "final_output_id"); p.visible && final != "" {
				var later bool
				if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM visual_node_outputs o JOIN visual_generation_tasks t ON t.id=? AND t.owner_user_id=? WHERE o.id=? AND o.project_id=t.project_id AND o.node_id=? AND o.created_at>=t.created_at AND (o.generation_task_id IS NULL OR o.generation_task_id!=t.id))`, req.TaskID, req.Owner, final, bound.String).Scan(&later); err != nil {
					return p, err
				}
				if later {
					p.visible = false
				}
			}
		}
	}
	if p.node != nil {
		p.inputRevision, err = project.BindGenerationOutputInput(p.inputRevision, entityedit.ID(p.node))
		if err != nil {
			return p, err
		}
		if p.visible {
			canvasSet(p.node, "asset_id", published.Asset.ID)
		}
	}
	p.candidate.Nodes, err = json.Marshal(p.nodes)
	if err != nil {
		return p, err
	}
	ids, err := canvasNodeIDs(p.current.Nodes)
	if err != nil {
		return p, err
	}
	p.history, err = canvasHistoryAssets(ctx, tx, req.Owner, req.Project, ids, "")
	if err != nil {
		return p, err
	}
	p.expected, err = project.ExpectedCanvasAssets(p.nodes)
	if err != nil {
		return p, err
	}
	existing, err := project.ExistingCanvasAssets(func() []entityedit.Item { var old []entityedit.Item; json.Unmarshal(p.current.Nodes, &old); return old }())
	if err != nil {
		return p, err
	}
	used, files, carried := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, a := range p.expected {
		used[a.ID] = true
		files[a.ID] = true
	}
	// Even a deleted node's actual result remains retained by its task.
	files[published.Asset.ID] = true
	used[published.Asset.ID] = true
	for _, id := range p.history {
		files[id] = true
		carried[id] = true
	}
	for _, id := range existing {
		if used[id] {
			carried[id] = true
		}
	}
	p.required, err = job.Intake.Plan.References()
	if err != nil {
		return p, err
	}
	for _, id := range p.required {
		files[id] = true
		carried[id] = true
	}
	sorted := func(m map[string]bool) []string {
		a := make([]string, 0, len(m))
		for id := range m {
			a = append(a, id)
		}
		slices.Sort(a)
		return a
	}
	metadata, history := sorted(used), sorted(carried)
	p.change = assets.ReferenceChange{RequestID: "generation-output-scope-v1-" + req.TaskID, Kind: "canvas", ResourceID: req.Project, ScopeID: job.Intake.Plan.ID(), Expected: p.current.Revision, Assets: sorted(files), MetadataAssets: &metadata, CarriedAssets: &history}
	return p, tx.Rollback()
}

func registerGeneratedOutput(ctx context.Context, tx *sql.Tx, req generationresult.Request, asset string, node entityedit.Item, snapshot, revision json.RawMessage, visible bool) error {
	var priorAsset, priorTask, priorNode string
	err := tx.QueryRowContext(ctx, `SELECT asset_id,generation_task_id,node_id FROM visual_node_outputs WHERE project_id=? AND source_key=?`, req.Project, "task:"+req.TaskID).Scan(&priorAsset, &priorTask, &priorNode)
	if err == nil {
		if priorTask != req.TaskID || priorNode != entityedit.ID(node) || priorAsset != asset {
			return intakeConflict()
		}
		return nil
	}
	if err != sql.ErrNoRows {
		return err
	}
	var maximum, finals int64
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0),COALESCE(SUM(CASE WHEN is_final=1 THEN 1 ELSE 0 END),0) FROM visual_node_outputs WHERE project_id=? AND node_id=?`, req.Project, entityedit.ID(node)).Scan(&maximum, &finals); err != nil {
		return err
	}
	var sequence int64
	if raw := node["output_sequence"]; len(raw) > 0 && string(raw) != "null" {
		if json.Unmarshal(raw, &sequence) != nil {
			return intakeConflict()
		}
	}
	if sequence > maximum {
		maximum = sequence
	}
	if maximum < 0 || maximum == math.MaxInt64 {
		return intakeConflict()
	}
	if visible {
		r, err := tx.ExecContext(ctx, `UPDATE visual_node_outputs SET is_final=0 WHERE project_id=? AND node_id=? AND is_final=1`, req.Project, entityedit.ID(node))
		if err != nil {
			return err
		}
		n, err := r.RowsAffected()
		if err != nil {
			return err
		}
		if n != finals {
			return intakeConflict()
		}
	}
	id := uuid.NewString()
	version := maximum + 1
	if asset == "" {
		return intakeConflict()
	}
	if err = canvasWriteOne(ctx, tx, `INSERT INTO visual_node_outputs(id,project_id,node_id,version,kind,asset_id,source,source_key,generation_task_id,input_snapshot,input_revision,is_final,created_at) VALUES(?,?,?,?,?,?,'generated',?,?,?,?,?,?)`, id, req.Project, entityedit.ID(node), version, req.Kind, asset, "task:"+req.TaskID, req.TaskID, string(snapshot), string(revision), visible, stamp()); err != nil {
		return err
	}
	if visible {
		canvasSet(node, "output_sequence", version)
		canvasSet(node, "approved", false)
		canvasSet(node, "final_output_id", id)
		canvasSet(node, "final_version", version)
	}
	return nil
}
