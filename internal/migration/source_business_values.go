package migration

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"sort"
	"strings"
)

// These are provider-owned Source contracts, NOT a generic UUID scanner. Each
// rule below names exact semantic slots; UUID-looking prose, task/model/card IDs
// and arbitrary URLs never become an asset selector.
// Source evidence: workshop/outputs/input_revision.py:input_asset_ids;
// outputs/snapshots.py:remap_input_revision; card_relations.py:media_ids;
// creative_assets.py:scene_model_assets; acceptance/snapshots.py:acceptance_records;
// snapshots/snapshot_graph.py:SnapshotResult and OWNED_RECORDS.
var sourceModelPath = regexp.MustCompile(`^assets/project-models/([0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})\.glb$`)

type sourceReference struct{ AssetID, ProjectID string }
type sourceRelations struct{ Cards, Tasks, Outputs, Scenes, Owners, Projects []string }
type sourceValue struct {
	refs         []sourceReference
	relations    sourceRelations
	err          error
	scopeProject string
}

func (v *sourceValue) obj(x any) map[string]any {
	if x == nil {
		return nil
	}
	m, ok := x.(map[string]any)
	if !ok {
		v.err = ErrSourceBusiness
	}
	return m
}
func (v *sourceValue) list(x any) []any {
	if x == nil {
		return nil
	}
	a, ok := x.([]any)
	if !ok {
		v.err = ErrSourceBusiness
	}
	return a
}
func (v *sourceValue) text(x any) string {
	if x == nil {
		return ""
	}
	s, ok := x.(string)
	if !ok {
		v.err = ErrSourceBusiness
	}
	return s
}
func (v *sourceValue) add(x any) {
	s := v.text(x)
	if s != "" {
		if !safeID(s) {
			v.err = ErrSourceBusiness
			return
		}
		v.refs = append(v.refs, sourceReference{AssetID: s})
	}
}
func (v *sourceValue) many(x any) {
	for _, s := range v.list(x) {
		v.add(s)
	}
}
func (v *sourceValue) items(x any, fields ...string) {
	for _, item := range v.list(x) {
		m := v.obj(item)
		for _, field := range fields {
			v.add(m[field])
		}
	}
}
func (v *sourceValue) model(x any) {
	s := v.text(x)
	if s == "" {
		return
	}
	if match := sourceModelPath.FindStringSubmatch(s); match != nil {
		v.add(match[1])
	}
}
func (v *sourceValue) relation(dst *[]string, x any) {
	s := v.text(x)
	if s != "" {
		*dst = append(*dst, s)
	}
}
func (v *sourceValue) relationsList(dst *[]string, x any) {
	for _, item := range v.list(x) {
		v.relation(dst, item)
	}
}
func (v *sourceValue) refsObject(x any) {
	m := v.obj(x)
	for _, f := range []string{"reference_asset_id", "first_frame_asset_id", "last_frame_asset_id"} {
		v.add(m[f])
	}
	for _, f := range []string{"reference_asset_ids", "audio_asset_ids", "video_asset_ids"} {
		v.many(m[f])
	}
	v.items(m["design_references"], "asset_id")
	for _, d := range v.list(m["design_references"]) {
		v.relation(&v.relations.Cards, v.obj(d)["card_id"])
	}
	// Source remap_input_revision explicitly maps asset: keys; edge: keys are
	// graph identities, never original files. Names maps key exact asset IDs.
	for _, f := range []string{"reference_subjects", "prompt_reference_names"} {
		for key := range v.obj(m[f]) {
			if strings.HasPrefix(key, "asset:") {
				v.add(strings.TrimPrefix(key, "asset:"))
			} else if f == "prompt_reference_names" && !strings.HasPrefix(key, "edge:") {
				v.add(key)
			}
		}
	}
	for _, key := range v.list(m["reference_order"]) {
		s := v.text(key)
		if strings.HasPrefix(s, "asset:") {
			v.add(strings.TrimPrefix(s, "asset:"))
		}
	}
}
func (v *sourceValue) draft(x any) {
	m := v.obj(x)
	v.refsObject(m)
	for _, p := range v.list(m["prompt_versions"]) {
		refs := v.obj(p)["references"]
		if _, ok := refs.(map[string]any); ok {
			v.refsObject(refs)
		}
	}
}
func (v *sourceValue) revision(x any) {
	m := v.obj(x)
	v.refsObject(m["references"])
	v.draft(m["draft"])
	v.items(m["resolved_inputs"], "asset_id")
}
func (v *sourceValue) canvas(x any) {
	for _, node := range v.list(x) {
		m := v.obj(node)
		v.add(m["asset_id"])
		v.draft(m["generation_draft"])
		v.relation(&v.relations.Cards, m["design_card_id"])
		v.relation(&v.relations.Tasks, m["generation_task_id"])
		v.relation(&v.relations.Outputs, m["final_output_id"])
	}
}
func (v *sourceValue) card(x any) {
	m := v.obj(x)
	for _, f := range []string{"adopted_asset_id", "parent_asset_id", "voice_asset_id"} {
		v.add(m[f])
	}
	v.many(m["candidate_asset_ids"])
	v.model(m["model_asset_key"])
	v.mediaProjects(m["media_projects"])
}
func (v *sourceValue) mediaProjects(x any) {
	for aid, p := range v.obj(x) {
		pid := v.text(p)
		if !safeID(aid) || pid != "" && !safeID(pid) {
			v.err = ErrSourceBusiness
			continue
		}
		v.refs = append(v.refs, sourceReference{aid, pid})
	}
}
func (v *sourceValue) previs(x any) {
	m := v.obj(x)
	for _, o := range v.list(m["objects"]) {
		v.model(v.obj(v.obj(o)["asset"])["path"])
	}
}
func (v *sourceValue) criteria(x any) {
	for _, criterion := range v.list(x) {
		v.many(v.obj(criterion)["reference_asset_ids"])
	}
}
func (v *sourceValue) acceptanceSnapshot(x any) {
	m := v.obj(x)
	v.criteria(m["criteria"])
	v.add(v.obj(m["output"])["asset_id"])
	inputs := v.obj(m["inputs"])
	v.items(inputs["assets"], "asset_id")
	v.items(inputs["provenance"], "asset_id")
}
func (v *sourceValue) script(x any) {
	for _, episode := range v.list(x) {
		for _, scene := range v.list(v.obj(episode)["scenes"]) {
			m := v.obj(scene)
			v.relation(&v.relations.Cards, m["scene_card_id"])
			for _, f := range []string{"character_card_ids", "prop_card_ids"} {
				v.relationsList(&v.relations.Cards, m[f])
			}
			for _, f := range []string{"character_bindings", "prop_bindings"} {
				for _, id := range v.obj(m[f]) {
					v.relation(&v.relations.Cards, id)
				}
			}
			for _, shot := range v.list(m["shots"]) {
				for _, block := range v.list(v.obj(shot)["blocks"]) {
					v.relation(&v.relations.Cards, v.obj(block)["speaker_card_id"])
				}
			}
		}
	}
}
func (v *sourceValue) storyboard(x any) {
	for _, shot := range v.list(x) {
		m := v.obj(shot)
		v.relationsList(&v.relations.Cards, m["card_ids"])
		v.relation(&v.relations.Scenes, v.obj(m["previs"])["scene_id"])
	}
}
func (v *sourceValue) links(x any) {
	for _, binding := range v.list(x) {
		m := v.obj(binding)
		v.relation(&v.relations.Cards, m["card_id"])
		v.relation(&v.relations.Scenes, m["previs_scene_id"])
	}
}
func (v *sourceValue) change(x any) {
	m := v.obj(x)
	if v.text(m["resource_kind"]) == "canvas" {
		v.scopeProject = v.text(m["resource_id"])
	}
	if p := v.text(m["visual_review_project"]); p != "" {
		if v.scopeProject != "" && v.scopeProject != p {
			v.err = ErrSourceBusiness
		}
		v.scopeProject = p
	}
	for _, f := range []string{"asset_ids", "metadata_asset_ids", "carried_asset_ids", "visual_project_retained_asset_ids"} {
		v.many(m[f])
	}
	v.add(v.obj(m["visual_evidence"])["source_asset_id"])
}
func (v *sourceValue) operation(x any) {
	m := v.obj(x)
	// Known Source receipt union: CanvasDocumentOut, ReferenceImageRegistered,
	// content pin {card_id,asset_id}, CardGenerationReceipt, PublicationReceipt.
	if nodes, ok := m["nodes"]; ok {
		v.canvas(nodes)
	}
	if card, ok := m["card"]; ok {
		v.card(card)
	}
	v.add(m["asset_id"])
	v.relation(&v.relations.Cards, m["card_id"])
	for key := range m {
		switch key {
		case "nodes", "edges", "groups", "categories", "project_card_ids", "revision", "updated_at", "project_id", "card", "reused", "asset_id", "card_id", "task_id", "asset_request_id":
		default:
			v.err = ErrSourceBusiness
		}
	}
}

// All known frozen JSON columns receive a semantic disposition. "metadata"
// means Source's typed contract contains no asset identity (not arbitrary JSON
// UUID matching); original bytes still remain in source.db and upgraded DB.
var sourceJSONRules = map[string]map[string]string{
	"visual_canvas_documents":   {"nodes": "canvas", "edges": "metadata", "categories": "metadata", "groups": "metadata", "project_card_ids": "cards"},
	"visual_node_outputs":       {"input_snapshot": "inputs", "input_revision": "revision"},
	"visual_generation_tasks":   {"request_payload": "request", "input_revision": "revision", "execution_info": "archive"},
	"visual_generation_batches": {"source_items": "inputs", "child_task_ids": "tasks"},
	"visual_asset_cards":        {"data": "card", "media_projects": "media_projects"},
	"visual_previs_scenes":      {"document": "previs", "script_source": "metadata"},
	"visual_scripts":            {"episodes": "script"}, "visual_storyboards": {"shots": "storyboard"},
	"visual_creation_links":               {"scenes": "links", "objects": "links"},
	"visual_acceptance_templates":         {"document": "acceptance_document"},
	"visual_acceptance_standard_versions": {"document": "acceptance_document"},
	"visual_acceptance_standards":         {"draft": "acceptance_document"},
	"visual_acceptance_runs":              {"snapshot": "acceptance_snapshot", "evidence": "evidence", "results": "metadata", "decisions": "metadata", "execution_result": "archive"},
	"visual_canvas_reference_mutations":   {"change": "change", "delivered_result": "metadata"},
	"project_operation_receipts":          {"result": "operation"},
	"visual_card_cleanups":                {"changed_cards": "card_list", "deleted_card_ids": "metadata", "detached_documents": "metadata", "reference_request_ids": "metadata"},
	"visual_card_cleanup_files":           {"data": "metadata"},
	"visual_composition_dispatches":       {"plan": "grid"},
	"visual_segment_handoffs":             {"nodes": "canvas", "result": "metadata"},
	"visual_snapshot_import_batches":      {"result": "snapshot"},
	"visual_migration_receipts":           {"receipt": "metadata"},
	"visual_certification_receipts":       {"result": "metadata"},
	"visual_review_dispatches":            {"executor": "review_executor"},
}
var snapshotTables = map[string]bool{"visual_canvas_documents": true, "visual_scripts": true, "visual_storyboards": true, "visual_asset_cards": true, "visual_project_settings": true, "visual_creation_links": true, "visual_previs_scenes": true, "visual_node_outputs": true, "visual_node_acceptance_bindings": true, "visual_acceptance_standards": true, "visual_acceptance_standard_versions": true, "visual_acceptance_runs": true, "visual_acceptance_asset_references": true, "visual_acceptance_repair_drafts": true}

func (v *sourceValue) snapshot(x any, depth int) {
	if depth > 4 {
		v.err = ErrSourceBusiness
		return
	}
	m := v.obj(x)
	pid := v.text(v.obj(v.obj(m["public"])["project"])["id"])
	v.relation(&v.relations.Projects, pid)
	for _, phase := range v.list(m["phases"]) {
		for _, row := range v.list(phase) {
			r := v.obj(row)
			table := v.text(r["table"])
			if !snapshotTables[table] {
				v.err = ErrSourceBusiness
				continue
			}
			values := v.obj(r["values"])
			v.relation(&v.relations.Owners, values["owner_user_id"])
			v.relation(&v.relations.Projects, values["project_id"])
			if ownProject := v.text(values["project_id"]); ownProject != "" && ownProject != pid {
				v.err = ErrSourceBusiness
			}
			start := len(v.refs)
			for field, rule := range sourceJSONRules[table] {
				v.rule(rule, values[field], depth+1)
			}
			switch table {
			case "visual_node_outputs":
				v.add(values["asset_id"])
				v.add(values["inspection_asset_id"])
			case "visual_acceptance_asset_references":
				v.add(values["asset_id"])
			}
			for i := start; i < len(v.refs); i++ {
				if v.refs[i].ProjectID == "" {
					v.refs[i].ProjectID = pid
				}
			}
		}
	}
}
func (v *sourceValue) rule(rule string, x any, depth int) {
	switch rule {
	case "canvas":
		v.canvas(x)
	case "inputs":
		v.items(x, "asset_id")
	case "revision":
		v.revision(x)
	case "request":
		m := v.obj(x)
		v.draft(m)
		v.items(m["input_snapshot"], "asset_id")
		v.revision(m["input_revision"])
	case "card":
		v.card(x)
	case "card_list":
		for _, card := range v.list(x) {
			v.card(card)
		}
	case "media_projects":
		v.mediaProjects(x)
	case "previs":
		v.previs(x)
	case "script":
		v.script(x)
	case "storyboard":
		v.storyboard(x)
	case "links":
		v.links(x)
	case "cards":
		v.relationsList(&v.relations.Cards, x)
	case "tasks":
		v.relationsList(&v.relations.Tasks, x)
	case "acceptance_document":
		v.criteria(v.obj(x)["criteria"])
	case "acceptance_snapshot":
		v.acceptanceSnapshot(x)
	case "evidence":
		v.items(x, "asset_id", "source_asset_id")
	case "change":
		v.change(x)
	case "review_executor":
		v.reviewExecutor(x)
	case "grid":
		v.items(v.obj(x)["items"], "asset_id")
	case "operation":
		v.operation(x)
	case "snapshot":
		v.snapshot(x, depth)
	case "delivery":
		m := v.obj(x)
		v.many(m["unavailable_asset_ids"])
		v.add(v.obj(m["asset"])["id"])
	case "metadata", "archive": // No interpretation of prose/provider payload as local asset identities.
	default:
		v.err = ErrSourceBusiness
	}
}
func parseSourceValue(rule string, raw []byte) (sourceValue, error) {
	var out sourceValue
	if len(raw) == 0 {
		return out, nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if uniqueJSON(d, 0) != nil {
		return out, ErrSourceBusiness
	}
	if _, e := d.Token(); e != io.EOF {
		return out, ErrSourceBusiness
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value any
	if d.Decode(&value) != nil {
		return out, ErrSourceBusiness
	}
	out.rule(rule, value, 0)
	if out.err != nil {
		return out, out.err
	}
	sort.Slice(out.refs, func(i, j int) bool {
		a, b := out.refs[i], out.refs[j]
		if a.ProjectID != b.ProjectID {
			return a.ProjectID < b.ProjectID
		}
		return a.AssetID < b.AssetID
	})
	dedup := out.refs[:0]
	for _, ref := range out.refs {
		if len(dedup) == 0 || dedup[len(dedup)-1] != ref {
			dedup = append(dedup, ref)
		}
	}
	out.refs = dedup
	return out, nil
}

// review/review_agent.py:freeze persists AgentReviewPlan in dispatch.executor;
// unlike the public connection projection, it DOES own frozen media facts.
func (v *sourceValue) reviewExecutor(x any) {
	p := v.obj(v.obj(x)["agent_plan"])
	if p == nil {
		return
	}
	v.scopeProject = v.text(p["project_id"])
	v.items(p["media"], "asset_id")
	v.items(p["evidence"], "asset_id", "source_asset_id")
	v.items(p["files"], "id")
	task := v.obj(p["task"])
	v.criteria(task["criteria"])
	v.add(v.obj(task["output"])["asset_id"])
}
