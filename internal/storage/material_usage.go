package storage

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

var materialIdentity = regexp.MustCompile(`[a-fA-F0-9]{8}(?:-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}`)

type MaterialUsage struct{ Projects *Projects }

func collectMaterialStrings(value string, into map[string]bool) {
	for _, match := range materialIdentity.FindAllString(value, -1) {
		into[match] = true
	}
}

func collectMaterialValue(value any, into map[string]bool) {
	switch typed := value.(type) {
	case string:
		collectMaterialStrings(typed, into)
	case []any:
		for _, item := range typed {
			collectMaterialValue(item, into)
		}
	case map[string]any:
		for key, item := range typed {
			collectMaterialStrings(key, into)
			collectMaterialValue(item, into)
		}
	}
}

func collectMaterialColumn(value any, into map[string]bool) {
	switch typed := value.(type) {
	case string:
		collectMaterialStrings(typed, into)
	case []byte:
		collectMaterialStrings(string(typed), into)
	}
}

// Read inventories every asset identity a cleanup must keep, matching the
// reference service's conservative JSON scan.
func (s MaterialUsage) Read(ctx context.Context, owner string) (json.RawMessage, error) {
	if s.Projects == nil || s.Projects.db == nil {
		return nil, fault.New(503, "material_usage_unavailable", "素材引用清单尚不可用")
	}
	frozen := map[string]bool{}
	active := map[string]bool{}
	revisions := map[string]int64{}
	rows, err := s.Projects.db.QueryContext(ctx, `SELECT id FROM visual_workshop_projects WHERE owner_user_id=?`, owner)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) > 0 {
		marks, args := "", []any{}
		for _, id := range ids {
			if marks != "" {
				marks += ","
			}
			marks += "?"
			args = append(args, id)
		}
		outputs, err := s.Projects.db.QueryContext(ctx, `SELECT asset_id,inspection_asset_id,input_snapshot,input_revision FROM visual_node_outputs WHERE project_id IN (`+marks+`)`, args...)
		if err != nil {
			return nil, err
		}
		for outputs.Next() {
			var asset, inspection, snapshot, revision any
			if err := outputs.Scan(&asset, &inspection, &snapshot, &revision); err != nil {
				outputs.Close()
				return nil, err
			}
			for _, value := range []any{asset, inspection, snapshot, revision} {
				collectMaterialColumn(value, frozen)
			}
		}
		outputs.Close()
		if err := outputs.Err(); err != nil {
			return nil, err
		}
		scenes, err := s.Projects.db.QueryContext(ctx, `SELECT document FROM visual_previs_scenes WHERE project_id IN (`+marks+`)`, args...)
		if err != nil {
			return nil, err
		}
		for scenes.Next() {
			var document any
			if err := scenes.Scan(&document); err != nil {
				scenes.Close()
				return nil, err
			}
			collectMaterialColumn(document, frozen)
		}
		scenes.Close()
		if err := scenes.Err(); err != nil {
			return nil, err
		}
		canvases, err := s.Projects.db.QueryContext(ctx, `SELECT project_id,nodes,revision FROM visual_canvas_documents WHERE project_id IN (`+marks+`)`, args...)
		if err != nil {
			return nil, err
		}
		for canvases.Next() {
			var id string
			var nodes []byte
			var revision int64
			if err := canvases.Scan(&id, &nodes, &revision); err != nil {
				canvases.Close()
				return nil, err
			}
			revisions[id] = revision
			var parsed []map[string]any
			if json.Unmarshal(nodes, &parsed) != nil {
				return nil, fault.New(409, "canvas_invalid", "画布节点无效")
			}
			for _, node := range parsed {
				draft, _ := node["generation_draft"].(map[string]any)
				versions, _ := draft["prompt_versions"].([]any)
				for _, version := range versions {
					if item, ok := version.(map[string]any); ok {
						collectMaterialValue(item["references"], frozen)
					}
				}
			}
		}
		canvases.Close()
		if err := canvases.Err(); err != nil {
			return nil, err
		}
	}
	tasks, err := s.Projects.db.QueryContext(ctx, `SELECT request_payload,input_revision,result_asset_id,status,project_id FROM visual_generation_tasks WHERE owner_user_id=?`, owner)
	if err != nil {
		return nil, err
	}
	for tasks.Next() {
		var payload, revision, result, status, project any
		if err := tasks.Scan(&payload, &revision, &result, &status, &project); err != nil {
			tasks.Close()
			return nil, err
		}
		for _, value := range []any{payload, revision, result} {
			collectMaterialColumn(value, frozen)
		}
		if text := materialText(status); text == "queued" || text == "submitting" || text == "pending" || text == "processing" || text == "cancelling" {
			if id := materialText(project); id != "" {
				active[id] = true
			}
		}
	}
	tasks.Close()
	if err := tasks.Err(); err != nil {
		return nil, err
	}
	batches, err := s.Projects.db.QueryContext(ctx, `SELECT source_items,result_asset_id,status,project_id FROM visual_generation_batches WHERE owner_user_id=?`, owner)
	if err != nil {
		return nil, err
	}
	for batches.Next() {
		var items, result, status, project any
		if err := batches.Scan(&items, &result, &status, &project); err != nil {
			batches.Close()
			return nil, err
		}
		for _, value := range []any{items, result} {
			collectMaterialColumn(value, frozen)
		}
		if text := materialText(status); text == "queued" || text == "processing" || text == "cancelling" {
			if id := materialText(project); id != "" {
				active[id] = true
			}
		}
	}
	batches.Close()
	if err := batches.Err(); err != nil {
		return nil, err
	}
	frozenIDs := make([]string, 0, len(frozen))
	for id := range frozen {
		frozenIDs = append(frozenIDs, id)
	}
	sort.Strings(frozenIDs)
	activeIDs := make([]string, 0, len(active))
	for id := range active {
		activeIDs = append(activeIDs, id)
	}
	sort.Strings(activeIDs)
	return json.Marshal(map[string]any{"frozen_asset_ids": frozenIDs, "active_project_ids": activeIDs, "project_revisions": revisions})
}

func materialText(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []byte:
		return string(typed)
	}
	return ""
}
