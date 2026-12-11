package project

import (
	"encoding/json"
	"slices"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/future-props-lab/visual-workshop/internal/contracts"
)

type Category struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Groups []string `json:"groups"`
}
type CanvasGroup struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Nodes []string `json:"node_ids"`
}
type CanvasInput struct {
	Expected      jsonio.Integer64  `json:"expected_revision"`
	Nodes         []entityedit.Item `json:"nodes"`
	Edges         []entityedit.Item `json:"edges"`
	Categories    []Category        `json:"categories"`
	Groups        []CanvasGroup     `json:"groups"`
	Cards         []string          `json:"project_card_ids"`
	mediaPrepared bool
	rawRequest    json.RawMessage
	supplied      map[string]map[string]json.RawMessage
}

func canvasError(code, message string) error { return fault.New(422, code, message) }
func nodeString(node entityedit.Item, key string) string {
	var value string
	_ = json.Unmarshal(node[key], &value)
	return value
}
func setNode(node entityedit.Item, key string, value any) { node[key], _ = json.Marshal(value) }
func mediaCanvasUnavailable() error {
	return fault.New(503, "canvas_media_editor_unavailable", "媒体节点编辑与历史素材保护仍待接入；原画布未改动")
}

// DecodeCanvas applies the provider's frozen structural declarations and the
// pure graph constraints. Current-row dependencies and retention are checked
// by the provider-owned writer before any document transaction.
func DecodeCanvas(raw json.RawMessage) (CanvasInput, error) {
	return decodeCanvas(raw, true)
}

// The internal flag also permits focused legacy/text-only compatibility checks.
func decodeCanvas(raw json.RawMessage, allowMedia bool) (CanvasInput, error) {
	original := slices.Clone(raw)
	var source map[string]json.RawMessage
	if json.Unmarshal(raw, &source) != nil || source == nil {
		return CanvasInput{}, canvasError("invalid_canvas", "需要画布对象")
	}
	var nodes []entityedit.Item
	var edges []entityedit.Item
	if json.Unmarshal(source["nodes"], &nodes) != nil {
		return CanvasInput{}, canvasError("invalid_canvas", "需要节点数组")
	}
	if value, ok := source["edges"]; ok {
		if json.Unmarshal(value, &edges) != nil {
			return CanvasInput{}, canvasError("invalid_canvas", "连线数组无效")
		}
	}
	supplied := map[string]map[string]json.RawMessage{}
	for _, node := range nodes {
		for _, key := range []string{"id", "title"} {
			if value := nodeString(node, key); value != "" {
				maximum := 120
				if key == "id" {
					maximum = 64
				}
				if utf8.RuneCountInString(value) > maximum {
					return CanvasInput{}, canvasError("invalid_canvas", "节点标识或标题过长")
				}
				setNode(node, key, textutil.Trim(value))
			}
		}

		kind := nodeString(node, "kind")
		if _, exists := supplied[entityedit.ID(node)]; exists {
			return CanvasInput{}, canvasError("invalid_canvas", "画布节点 ID 不能重复")
		}
		supplied[entityedit.ID(node)] = entityedit.Clone([]entityedit.Item{node})[0]
		if slices.Contains([]string{"image", "video", "audio"}, kind) {
			if !allowMedia {
				return CanvasInput{}, mediaCanvasUnavailable()
			}
			if draft := node["generation_draft"]; len(draft) > 0 && string(draft) != "null" {
				normalized, err := NormalizeMediaDraft(kind, draft)
				if err != nil {
					return CanvasInput{}, err
				}
				node["generation_draft"] = normalized
			}
		}

	}
	for _, edge := range edges {
		for _, key := range []string{"id", "source_node_id", "target_node_id"} {
			if value := nodeString(edge, key); value != "" {
				if utf8.RuneCountInString(value) > 64 {
					return CanvasInput{}, canvasError("invalid_canvas", "连线标识过长")
				}
				setNode(edge, key, textutil.Trim(value))
			}
		}
	}
	source["nodes"], _ = json.Marshal(nodes)
	if _, ok := source["edges"]; ok {
		source["edges"], _ = json.Marshal(edges)
	}
	if groups, ok := source["groups"]; ok && string(groups) != "null" {
		var values []CanvasGroup
		if json.Unmarshal(groups, &values) != nil {
			return CanvasInput{}, canvasError("invalid_canvas", "编组无效")
		}
		for i := range values {
			if utf8.RuneCountInString(values[i].Title) > 120 {
				return CanvasInput{}, canvasError("invalid_canvas", "编组名称过长")
			}
			values[i].Title = textutil.Trim(values[i].Title)
		}
		source["groups"], _ = json.Marshal(values)
	}
	raw, err := json.Marshal(source)
	if err != nil {
		return CanvasInput{}, err
	}
	normalized, err := contracts.Canvas(raw)
	if allowMedia {
		normalized, err = contracts.InputVersionCanvas(raw)
	}
	if err != nil {
		return CanvasInput{}, err
	}
	var input CanvasInput
	if err := json.Unmarshal(normalized, &input); err != nil {
		return input, err
	}
	input.supplied = supplied
	input.mediaPrepared = allowMedia
	input.rawRequest = original
	if err := input.validateGraph(); err != nil {
		return CanvasInput{}, err
	}
	return input, nil
}

func (in CanvasInput) validateGraph() error {
	invalid := func() error { return canvasError("invalid_canvas", "画布的节点、连线、分类或编组无效") }
	nodes := map[string]entityedit.Item{}
	for _, node := range in.Nodes {
		id := entityedit.ID(node)
		if id == "" || nodeString(node, "title") == "" || nodes[id] != nil {
			return invalid()
		}
		nodes[id] = node
	}
	edges := map[string]bool{}
	pairs := map[[2]string]bool{}
	outgoing := map[string][]string{}
	incoming := map[string]int{}
	for id := range nodes {
		incoming[id] = 0
	}
	for _, edge := range in.Edges {
		id, source, target := entityedit.ID(edge), nodeString(edge, "source_node_id"), nodeString(edge, "target_node_id")
		fixed := nodeString(edge, "binding") == "fixed"
		hasOutput := len(edge["output_id"]) > 0 && string(edge["output_id"]) != "null"
		pair := [2]string{source, target}
		if id == "" || source == target || edges[id] || pairs[pair] || nodes[source] == nil || nodes[target] == nil || fixed != hasOutput {
			return invalid()
		}

		sourceKind, targetKind := nodeString(nodes[source], "kind"), nodeString(nodes[target], "kind")
		if targetKind == "text" && sourceKind != "text" || targetKind == "image" && sourceKind != "image" && sourceKind != "text" || targetKind == "audio" && sourceKind != "audio" && sourceKind != "text" {
			return invalid()
		}
		if targetKind == "audio" && sourceKind != "text" {
			draft, err := canvasAssetObject(nodes[target]["generation_draft"])
			if err != nil {
				return err
			}
			if nodeString(draft, "mode") == "sfx" {
				return invalid()
			}
		}
		edges[id] = true
		pairs[pair] = true
		outgoing[source] = append(outgoing[source], target)
		incoming[target]++
	}
	ready := []string{}
	for id, count := range incoming {
		if count == 0 {
			ready = append(ready, id)
		}
	}
	visited := 0
	for len(ready) > 0 {
		id := ready[0]
		ready = ready[1:]
		visited++
		for _, target := range outgoing[id] {
			incoming[target]--
			if incoming[target] == 0 {
				ready = append(ready, target)
			}
		}
	}
	if visited != len(nodes) {
		return invalid()
	}
	groupIDs, members := map[string]bool{}, map[string]bool{}
	for _, g := range in.Groups {
		if g.Title == "" || groupIDs[g.ID] || nodes[g.ID] != nil {
			return invalid()
		}
		groupIDs[g.ID] = true
		for _, id := range g.Nodes {
			if nodes[id] == nil || members[id] {
				return invalid()
			}
			members[id] = true
		}
	}
	categories := map[string]bool{}
	for _, c := range in.Categories {
		if categories[c.ID] {
			return invalid()
		}
		categories[c.ID] = true
		groups := map[string]bool{}
		for _, g := range c.Groups {
			if textutil.Trim(g) == "" || groups[g] {
				return invalid()
			}
			groups[g] = true
		}
	}
	if in.Categories != nil {
		for _, node := range in.Nodes {
			if c := nodeString(node, "category_id"); c != "" && !categories[c] {
				return invalid()
			}
		}
	}
	cards := map[string]bool{}
	for _, id := range in.Cards {
		if cards[id] {
			return invalid()
		}
		cards[id] = true
	}
	return nil
}
