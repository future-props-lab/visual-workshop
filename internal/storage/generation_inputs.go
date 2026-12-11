package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"strconv"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

// SnapshotGenerationInput reads one transaction-consistent, owner-scoped local
// snapshot. It neither reserves the canvas nor grants execution: the eventual
// writer must recheck canvas/design scope in its own commit transaction.
func (s *Projects) SnapshotGenerationInput(ctx context.Context, owner, id string, raw json.RawMessage, rules generationinput.ReferenceRules) (generationinput.Resolved, error) {
	request, err := generationinput.Normalize(raw)
	if err != nil {
		return generationinput.Resolved{}, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return generationinput.Resolved{}, err
	}
	defer tx.Rollback()
	result, err := resolveGenerationInput(ctx, tx, owner, id, request, rules)
	if err != nil {
		return result, err
	}
	if err = tx.Rollback(); err != nil {
		return generationinput.Resolved{}, err
	}
	return result, ctx.Err()
}
func resolveGenerationInput(ctx context.Context, q canvasHistoryQuery, owner, id string, request generationinput.Request, rules generationinput.ReferenceRules) (generationinput.Resolved, error) {
	if _, err := load(ctx, q, owner, id); err != nil {
		return generationinput.Resolved{}, err
	}
	var arguments map[string]json.RawMessage
	if json.Unmarshal(request.Arguments, &arguments) != nil {
		return generationinput.Resolved{}, fault.New(422, "validation_error", "生成输入无效")
	}
	target := generationText(arguments["canvas_node_id"])
	facts := generationinput.Facts{ProjectID: id, Outputs: map[string]generationinput.Output{}}
	if target == "" {
		return generationinput.Resolve(request, facts, rules)
	}
	current, err := loadCanvas(ctx, q, owner, id)
	if err != nil {
		return generationinput.Resolved{}, err
	}
	// Validate stored structures before handing their maps to the pure resolver.
	// Use its original bytes as facts; this does not rewrite a document on read.
	var nodes, edges []entityedit.Item
	if json.Unmarshal(current.Nodes, &nodes) != nil || json.Unmarshal(current.Edges, &edges) != nil {
		return generationinput.Resolved{}, fault.New(503, "invalid_canvas", "原画布结构无法核验")
	}
	raw, err := json.Marshal(map[string]any{"expected_revision": current.Revision, "nodes": nodes, "edges": edges, "categories": json.RawMessage(current.Categories), "groups": json.RawMessage(current.Groups), "project_card_ids": current.Cards})
	if err != nil {
		return generationinput.Resolved{}, err
	}
	if _, err = project.DecodeCanvas(raw); err != nil {
		return generationinput.Resolved{}, err
	}
	facts.Canvas = &generationinput.Canvas{ProjectID: id, Revision: current.Revision, Nodes: nodes, Edges: edges}
	nodeMap := map[string]entityedit.Item{}
	for _, node := range nodes {
		nodeMap[entityedit.ID(node)] = node
	}
	for _, edge := range edges {
		if canvasItemString(edge, "target_node_id") != target {
			continue
		}
		source := nodeMap[canvasItemString(edge, "source_node_id")]
		output := canvasItemString(source, "final_output_id")
		if canvasItemString(edge, "binding") == "fixed" {
			output = canvasItemString(edge, "output_id")
		}
		if output == "" {
			continue
		}
		if _, exists := facts.Outputs[output]; exists {
			continue
		}
		var out generationinput.Output
		var asset, text sql.NullString
		// Never load private text/asset values from a foreign account/project.
		err := q.QueryRowContext(ctx, `SELECT o.project_id,o.node_id,o.version,o.asset_id,o.text FROM visual_node_outputs o JOIN visual_workshop_projects p ON p.id=o.project_id WHERE o.id=? AND p.owner_user_id=? AND o.project_id=?`, output, owner, id).Scan(&out.ProjectID, &out.NodeID, &out.Version, &asset, &text)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return generationinput.Resolved{}, err
		}
		if asset.Valid {
			value := asset.String
			out.AssetID = &value
		}
		if text.Valid {
			value := text.String
			out.Text = &value
		}
		facts.Outputs[output] = out
	}
	allowed, err := generationDesignAllowed(ctx, q, owner, current, target, nodeMap, edges)
	if err != nil {
		return generationinput.Resolved{}, err
	}
	facts.Design = generationinput.DesignFacts{ProjectID: id, NodeID: target, Checked: true, Allowed: allowed}
	return generationinput.Resolve(request, facts, rules)
}
func generationText(raw json.RawMessage) string {
	var text string
	_ = json.Unmarshal(raw, &text)
	return text
}
func generationDesignAllowed(ctx context.Context, q canvasHistoryQuery, owner string, current project.Canvas, target string, nodes map[string]entityedit.Item, edges []entityedit.Item) (bool, error) {
	ids := map[string]bool{}
	collect := func(node entityedit.Item) {
		if id := canvasItemString(node, "design_card_id"); id != "" {
			ids[id] = true
		}
	}
	node := nodes[target]
	collect(node)
	var draft map[string]json.RawMessage
	if raw := node["generation_draft"]; len(raw) > 0 && string(raw) != "null" {
		if json.Unmarshal(raw, &draft) != nil {
			return false, fault.New(503, "invalid_canvas", "原设定输入无效")
		}
	}
	if raw, ok := draft["design_references"]; ok && string(raw) != "null" {
		var references []map[string]json.RawMessage
		if json.Unmarshal(raw, &references) != nil {
			return false, fault.New(503, "invalid_canvas", "原设定引用无效")
		}
		for _, ref := range references {
			if id := generationText(ref["card_id"]); id != "" {
				ids[id] = true
			} else {
				return false, fault.New(503, "invalid_canvas", "原设定引用无效")
			}
		}
	}
	for _, edge := range edges {
		if canvasItemString(edge, "target_node_id") == target {
			collect(nodes[canvasItemString(edge, "source_node_id")])
		}
	}
	members := map[string]bool{}
	for _, id := range current.Cards {
		members[id] = true
	}
	for id := range ids {
		if !members[id] {
			return false, nil
		}
		var data string
		err := q.QueryRowContext(ctx, `SELECT data FROM visual_asset_cards WHERE owner_user_id=? AND id=?`, owner, id).Scan(&data)
		if err == sql.ErrNoRows {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if len(data) > 16<<20 {
			return false, fault.New(503, "invalid_card", "原设定内容超过核验范围")
		}
		d := json.NewDecoder(bytes.NewBufferString(data))
		d.UseNumber()
		var fields map[string]any
		var trailing any
		if d.Decode(&fields) != nil || fields == nil || d.Decode(&trailing) != io.EOF {
			return false, fault.New(503, "invalid_card", "原设定内容无法核验")
		}
		if generationJSONTruth(fields["archived"]) {
			return false, nil
		}
	}
	return true, nil
}

// This one Source JSON marker uses Python truthiness, not a model DTO scalar
// conversion. It never changes or returns the original card data.
func generationJSONTruth(v any) bool {
	switch value := v.(type) {
	case nil:
		return false
	case bool:
		return value
	case string:
		return value != ""
	case []any:
		return len(value) > 0
	case map[string]any:
		return len(value) > 0
	case json.Number:
		n, _ := strconv.ParseFloat(string(value), 64)
		return n != 0
	default:
		return true
	}
}
