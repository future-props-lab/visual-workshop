package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

type snapshotOutputRow struct {
	ID               string
	NodeID           string
	Version          int64
	Kind             string
	AssetID          *string
	Inspection       *string
	Text             *string
	Source           string
	GenerationTaskID *string
	InputSnapshot    json.RawMessage
	InputRevision    json.RawMessage
	IsFinal          bool
	CreatedAt        string
}

func (s ProjectSnapshots) writeSnapshotProject(ctx context.Context, projectID string, payload snapshotImportPayload, checked snapshotValidated, assetIDs map[string]string, prepared retention.Prepared, scope operations.Scope, fresh func(context.Context) error) (snapshotImportReceipt, error) {
	var zero snapshotImportReceipt
	owner := scope.Owner
	receipt := snapshotImportReceipt{ProjectID: projectID, Warnings: []SnapshotWarning{}, ReferenceRequest: prepared.RequestID}
	nodeIDs := map[string]string{}
	for id := range checked.NodeKinds {
		nodeIDs[id] = uuid.NewString()
	}
	edgeOrder, err := project.SnapshotEdgeIDs(checked.Nodes, checked.Edges, checked.Outputs)
	if err != nil {
		return zero, err
	}
	edgeIDs := map[string]string{}
	for _, id := range edgeOrder {
		edgeIDs[id] = uuid.NewString()
	}
	var parsed []snapshotOutput
	outputIDs := map[string]string{}
	for _, raw := range checked.Outputs {
		var value snapshotOutput
		if err := json.Unmarshal(raw, &value); err != nil {
			return zero, snapshotAcceptedError("节点输出历史无效")
		}
		parsed = append(parsed, value)
		outputIDs[value.ID] = uuid.NewString()
	}
	sceneIDs := map[string]string{}
	for _, id := range payload.PrevisSceneIDs {
		if id != "" {
			sceneIDs[id] = uuid.NewString()
		}
	}
	settingIDs := map[string]string{}
	for _, raw := range checked.Settings {
		var value struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &value) != nil || value.ID == "" {
			return zero, snapshotAcceptedError("项目设定标识无效")
		}
		settingIDs[value.ID] = uuid.NewString()
	}
	canvas, err := project.ImportSnapshotCanvas(checked.Nodes, checked.Edges, checked.Groups, assetIDs, nodeIDs, edgeIDs, outputIDs)
	if err != nil {
		return zero, err
	}
	for _, id := range canvas.ModelDropped {
		receipt.Warnings = append(receipt.Warnings, SnapshotWarning{Code: "model_binding_unavailable", Field: "canvas.nodes." + id + ".generation_draft.model_id", Message: "原生成模型在当前账号中不可用，请重新选择。"})
	}
	rows := []snapshotOutputRow{}
	nodeCandidates := map[string][]int{}
	for _, value := range parsed {
		row := snapshotOutputRow{ID: outputIDs[value.ID], NodeID: nodeIDs[value.NodeID], Version: value.Version, Kind: value.Kind, Source: value.Source, GenerationTaskID: value.GenerationTaskID, CreatedAt: snapshotTime(value.CreatedAt)}
		if value.AssetID != nil {
			next, ok := assetIDs[*value.AssetID]
			if !ok {
				return zero, snapshotAcceptedError("历史素材未包含在快照中")
			}
			row.AssetID = &next
		}
		if value.InspectionAsset != nil {
			next, ok := assetIDs[*value.InspectionAsset]
			if !ok {
				return zero, snapshotAcceptedError("检查素材未包含在快照中")
			}
			row.Inspection = &next
		}
		row.Text = value.Text
		snapshot := make([]entityedit.Item, 0, len(value.InputSnapshot))
		for _, item := range value.InputSnapshot {
			cloned := entityedit.Item{}
			for key, raw := range item {
				cloned[key] = append(json.RawMessage{}, raw...)
			}
			if edge := nodeStringValue(cloned, "edge_id"); edge != "" {
				if next, ok := edgeIDs[edge]; ok {
					canvasSet(cloned, "edge_id", next)
				}
			}
			if node := nodeStringValue(cloned, "node_id"); node != "" {
				if next, ok := nodeIDs[node]; ok {
					canvasSet(cloned, "node_id", next)
				}
			}
			if output := nodeStringValue(cloned, "output_id"); output != "" {
				next, ok := outputIDs[output]
				if !ok {
					return zero, snapshotAcceptedError("提交输入输出未包含在快照中")
				}
				canvasSet(cloned, "output_id", next)
			}
			if asset := nodeStringValue(cloned, "asset_id"); asset != "" {
				next, ok := assetIDs[asset]
				if !ok {
					return zero, snapshotAcceptedError("提交输入素材未包含在快照中")
				}
				canvasSet(cloned, "asset_id", next)
			}
			snapshot = append(snapshot, cloned)
		}
		row.InputSnapshot, _ = json.Marshal(snapshot)
		row.InputRevision, err = remapSnapshotRevision(value.InputRevision, nodeIDs, edgeIDs, outputIDs, assetIDs)
		if err != nil {
			return zero, err
		}
		nodeCandidates[nodeIDs[value.NodeID]] = append(nodeCandidates[nodeIDs[value.NodeID]], len(rows))
		rows = append(rows, row)
	}
	var oldNodes, newNodes []entityedit.Item
	if json.Unmarshal(checked.Nodes, &oldNodes) != nil || json.Unmarshal(canvas.Nodes, &newNodes) != nil {
		return zero, snapshotAcceptedError("视觉画布结构无效")
	}
	newByID := map[string]int{}
	for index, node := range newNodes {
		newByID[entityedit.ID(node)] = index
	}
	legacy := []snapshotOutputRow{}
	for _, old := range oldNodes {
		oldID := entityedit.ID(old)
		newID := nodeIDs[oldID]
		index, ok := newByID[newID]
		if !ok {
			return zero, snapshotAcceptedError("视觉画布节点身份无效")
		}
		node := newNodes[index]
		candidates := nodeCandidates[newID]
		finalOld := nodeStringValue(old, "final_output_id")
		var final *snapshotOutputRow
		if finalOld != "" {
			found := false
			for _, at := range candidates {
				if rows[at].ID == outputIDs[finalOld] {
					rows[at].IsFinal = true
					final = &rows[at]
					found = true
					break
				}
			}
			if !found {
				return zero, snapshotAcceptedError("最终版本不属于节点")
			}
		} else if len(candidates) > 0 {
			for _, at := range candidates {
				if rows[at].IsFinal {
					return zero, snapshotAcceptedError("节点历史缺少最终版本")
				}
			}
		} else {
			asset := nodeStringValue(old, "asset_id")
			text := nodeStringValue(old, "text")
			if asset != "" || (nodeStringValue(old, "kind") == "text" && text != "") {
				row := snapshotOutputRow{ID: uuid.NewString(), NodeID: newID, Version: 1, Kind: nodeStringValue(old, "kind"), Source: "legacy", InputSnapshot: json.RawMessage(`[]`), IsFinal: true, CreatedAt: stamp()}
				if asset != "" {
					next, ok := assetIDs[asset]
					if !ok {
						return zero, snapshotAcceptedError("历史素材未包含在快照中")
					}
					row.AssetID = &next
				}
				if row.Kind == "text" {
					row.Text = &text
				}
				legacy = append(legacy, row)
				final = &legacy[len(legacy)-1]
			}
		}
		sequence := int64(0)
		if raw := old["output_sequence"]; len(raw) > 0 && string(raw) != "null" {
			_ = json.Unmarshal(raw, &sequence)
		}
		for _, at := range candidates {
			if rows[at].Version > sequence {
				sequence = rows[at].Version
			}
		}
		if final != nil {
			if final.Version > sequence {
				sequence = final.Version
			}
			canvasSet(node, "final_output_id", final.ID)
			canvasSet(node, "final_version", final.Version)
			if final.AssetID != nil {
				canvasSet(node, "asset_id", *final.AssetID)
			}
			if nodeStringValue(node, "kind") == "text" {
				text := ""
				if final.Text != nil {
					text = *final.Text
				}
				canvasSet(node, "text", text)
			}
		} else {
			canvasSet(node, "final_output_id", nil)
			canvasSet(node, "final_version", nil)
		}
		canvasSet(node, "output_sequence", sequence)
		newNodes[index] = node
	}
	canvasNodes, err := json.Marshal(newNodes)
	if err != nil {
		return zero, err
	}
	rows = append(rows, legacy...)
	now := stamp()
	err = sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		if err := s.Projects.References.Record(ctx, tx, prepared, 0, false); err != nil {
			return err
		}
		if err := operations.RequireProjectUpdate(tx.ExecContext(ctx, `UPDATE visual_canvas_documents SET nodes=?,edges=?,categories=?,groups=?,project_card_ids='[]',revision=0,updated_at=? WHERE project_id=? AND revision=0`, string(canvasNodes), string(canvas.Edges), string(checked.Categories), string(canvas.Groups), now, projectID)); err != nil {
			return err
		}
		for _, row := range rows {
			var asset, inspection, text, task, revision any
			if row.AssetID != nil {
				asset = *row.AssetID
			}
			if row.Inspection != nil {
				inspection = *row.Inspection
			}
			if row.Text != nil {
				text = *row.Text
			}
			if row.GenerationTaskID != nil {
				task = *row.GenerationTaskID
			}
			if len(row.InputRevision) > 0 && string(row.InputRevision) != "null" {
				revision = string(row.InputRevision)
			}
			if err := operations.RequireProjectInsert(tx.ExecContext(ctx, `INSERT INTO visual_node_outputs(id,project_id,node_id,version,kind,asset_id,inspection_asset_id,text,source,source_key,generation_task_id,input_snapshot,input_revision,is_final,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, row.ID, projectID, row.NodeID, row.Version, row.Kind, asset, inspection, text, row.Source, "snapshot:"+row.ID, task, string(row.InputSnapshot), revision, row.IsFinal, row.CreatedAt)); err != nil {
				return err
			}
		}
		for _, raw := range checked.Settings {
			var value struct {
				ID     string `json:"id"`
				Kind   string `json:"kind"`
				Title  string `json:"title"`
				Design string `json:"design"`
			}
			if json.Unmarshal(raw, &value) != nil {
				return snapshotAcceptedError("项目设定结构无效")
			}
			if err := operations.RequireProjectInsert(tx.ExecContext(ctx, `INSERT INTO visual_project_settings(id,project_id,kind,title,design,card_id,revision) VALUES(?,?,?,?,?,NULL,0)`, settingIDs[value.ID], projectID, value.Kind, value.Title, value.Design)); err != nil {
				return err
			}
		}
		if payload.Script != nil {
			episodes, detached := project.SnapshotScript(payload.Script.Episodes, settingIDs)
			if detached {
				receipt.Warnings = append(receipt.Warnings, SnapshotWarning{Code: "storyboard_cards_detached", Field: "script.episodes.scenes", Message: "剧本与 Block 已导入；账号素材关联需要在目标项目重新选择。"})
			}
			if err := operations.RequireProjectInsert(tx.ExecContext(ctx, `INSERT INTO visual_scripts(project_id,episodes,revision) VALUES(?,?,?)`, projectID, string(episodes), payload.Script.Revision)); err != nil {
				return err
			}
		}
		if payload.Storyboard != nil {
			shots, detached := project.SnapshotStoryboard(payload.Storyboard.Shots, nodeIDs, sceneIDs)
			if detached {
				receipt.Warnings = append(receipt.Warnings, SnapshotWarning{Code: "storyboard_cards_detached", Field: "storyboard.shots.card_ids", Message: "镜头设计已导入；账号设定库中的卡片关联需要在目标项目重新选择。"})
			}
			if err := operations.RequireProjectInsert(tx.ExecContext(ctx, `INSERT INTO visual_storyboards(project_id,shots,revision) VALUES(?,?,0)`, projectID, string(shots))); err != nil {
				return err
			}
		}
		for index, value := range checked.Scenes {
			document := project.RemapSceneModels(value.Document, assetIDs)
			id := uuid.NewString()
			if index < len(payload.PrevisSceneIDs) && payload.PrevisSceneIDs[index] != "" {
				id = sceneIDs[payload.PrevisSceneIDs[index]]
			}
			if err := operations.RequireProjectInsert(tx.ExecContext(ctx, `INSERT INTO visual_previs_scenes(id,project_id,title,format_version,document,revision,created_at,updated_at,script_source) VALUES(?,?,?,?,?,0,?,?,?)`, id, projectID, value.Title, *value.FormatVersion, string(document), now, now, nullableJSON(value.ScriptSource))); err != nil {
				return err
			}
		}
		if len(checked.Accepted) > 0 {
			if err := importSnapshotAcceptance(ctx, tx, owner, projectID, checked.Accepted, nodeIDs, outputIDs, assetIDs); err != nil {
				return err
			}
		}
		if err := operations.Record(ctx, tx, scope, receipt); err != nil {
			return err
		}
		return fresh(ctx)
	})
	if err != nil {
		return zero, err
	}
	return receipt, nil
}

func importSnapshotAcceptance(ctx context.Context, tx *sql.Tx, owner, projectID string, raw json.RawMessage, nodes, outputs, assets map[string]string) error {
	var value struct {
		FormatVersion    int             `json:"format_version"`
		Draft            json.RawMessage `json:"draft"`
		Required         bool            `json:"required"`
		PublishedVersion int64           `json:"published_version"`
		Bindings         []struct {
			NodeID   string  `json:"node_id"`
			SchemeID *string `json:"scheme_id"`
		} `json:"bindings"`
		Versions []struct {
			ID       string          `json:"id"`
			Version  int64           `json:"version"`
			Document json.RawMessage `json:"document"`
		} `json:"versions"`
		Runs []struct {
			ID              string          `json:"id"`
			NodeID          string          `json:"node_id"`
			OutputID        string          `json:"output_id"`
			StandardID      string          `json:"standard_id"`
			PreviousRunID   *string         `json:"previous_run_id"`
			Snapshot        json.RawMessage `json:"snapshot"`
			Results         json.RawMessage `json:"results"`
			Evidence        json.RawMessage `json:"evidence"`
			Decisions       json.RawMessage `json:"decisions"`
			Status          string          `json:"status"`
			SchemeID        *string         `json:"scheme_id"`
			ExecutionResult json.RawMessage `json:"execution_result"`
		} `json:"runs"`
		Repairs []struct {
			RunID string `json:"run_id"`
			Text  string `json:"text"`
		} `json:"repairs"`
	}
	if json.Unmarshal(raw, &value) != nil {
		return snapshotAcceptedError("验收快照格式或引用无效")
	}
	if value.FormatVersion != 0 && value.FormatVersion != 1 && value.FormatVersion != 2 {
		return snapshotAcceptedError("未知验收快照版本")
	}
	now := stamp()
	seenNodes := map[string]bool{}
	for _, binding := range value.Bindings {
		node, ok := nodes[binding.NodeID]
		if !ok || seenNodes[node] {
			return snapshotAcceptedError("节点方案绑定无效")
		}
		seenNodes[node] = true
		var scheme any
		if binding.SchemeID != nil {
			scheme = *binding.SchemeID
		}
		if err := operations.RequireProjectInsert(tx.ExecContext(ctx, `INSERT INTO visual_node_acceptance_bindings(id,owner_user_id,project_id,node_id,scheme_id,revision) VALUES(?,?,?,?,?,0)`, uuid.NewString(), owner, projectID, node, scheme)); err != nil {
			return err
		}
	}
	versionIDs := map[string]string{}
	numbers := map[int64]bool{}
	for _, version := range value.Versions {
		if version.ID == "" || version.Version < 1 || versionIDs[version.ID] != "" || numbers[version.Version] {
			return snapshotAcceptedError("标准版本无效")
		}
		versionIDs[version.ID] = uuid.NewString()
		numbers[version.Version] = true
	}
	if value.PublishedVersion != 0 && !numbers[value.PublishedVersion] {
		return snapshotAcceptedError("生效标准缺失")
	}
	document := func(raw json.RawMessage) (json.RawMessage, error) {
		if len(raw) == 0 || string(raw) == "null" {
			return nil, snapshotAcceptedError("验收标准结构无效")
		}
		remapped := project.SnapshotAcceptanceDocument(raw, nodes, assets)
		var check map[string]any
		if json.Unmarshal(remapped, &check) != nil {
			return nil, snapshotAcceptedError("验收标准结构无效")
		}
		return remapped, nil
	}
	draft := value.Draft
	if len(draft) == 0 || string(draft) == "null" {
		draft = json.RawMessage(`{"title":"历史标准","criteria":[],"node_ids":[]}`)
	}
	draft, err := document(draft)
	if err != nil {
		return err
	}
	if err := operations.RequireProjectInsert(tx.ExecContext(ctx, `INSERT INTO visual_acceptance_standards(project_id,owner_user_id,draft,published_version,required,revision) VALUES(?,?,?,?,?,0)`, projectID, owner, string(draft), value.PublishedVersion, value.Required)); err != nil {
		return err
	}
	for _, version := range value.Versions {
		mapped, err := document(version.Document)
		if err != nil {
			return err
		}
		id := versionIDs[version.ID]
		if err := operations.RequireProjectInsert(tx.ExecContext(ctx, `INSERT INTO visual_acceptance_standard_versions(id,owner_user_id,project_id,version,document,created_at) VALUES(?,?,?,?,?,?)`, id, owner, projectID, version.Version, string(mapped), now)); err != nil {
			return err
		}
		for _, asset := range project.AcceptanceAssets(mapped) {
			if err := insertSnapshotAcceptanceAsset(ctx, tx, id, asset, projectID); err != nil {
				return err
			}
		}
	}
	runIDs := map[string]string{}
	for _, run := range value.Runs {
		if run.ID == "" || runIDs[run.ID] != "" {
			return snapshotAcceptedError("验收记录标识重复")
		}
		runIDs[run.ID] = uuid.NewString()
	}
	for _, run := range value.Runs {
		node, okNode := nodes[run.NodeID]
		output, okOutput := outputs[run.OutputID]
		standardID, okStandard := versionIDs[run.StandardID]
		if !okNode || !okOutput || !okStandard {
			return snapshotAcceptedError("验收引用不在快照中")
		}
		evidenceRaw := []map[string]any{}
		if len(run.Evidence) > 0 && string(run.Evidence) != "null" {
			if json.Unmarshal(run.Evidence, &evidenceRaw) != nil {
				return snapshotAcceptedError("验收证据结构无效")
			}
		}
		evidenceIDs := map[string]string{}
		assetRefs := map[string]bool{}
		for _, entry := range evidenceRaw {
			id, _ := entry["id"].(string)
			if id == "" || evidenceIDs[id] != "" {
				return snapshotAcceptedError("验收证据标识重复")
			}
			next := uuid.NewString()
			evidenceIDs[id] = next
			entry["id"] = next
			for _, key := range []string{"asset_id", "source_asset_id"} {
				if entry[key] != nil {
					mapped, err := mapAsset(entry[key], assets)
					if err != nil {
						return err
					}
					entry[key] = mapped
					if value, ok := mapped.(string); ok && value != "" {
						assetRefs[value] = true
					}
				}
			}
		}
		evidence, _ := json.Marshal(evidenceRaw)
		remapEvidence := func(raw json.RawMessage, keys ...string) (json.RawMessage, error) {
			if len(raw) == 0 || string(raw) == "null" {
				return raw, nil
			}
			var list []map[string]any
			if json.Unmarshal(raw, &list) != nil {
				return nil, snapshotAcceptedError("验收结果结构无效")
			}
			for _, entry := range list {
				if ids, ok := entry["evidence_ids"].([]any); ok {
					next := []any{}
					for _, identity := range ids {
						id, _ := identity.(string)
						mapped, found := evidenceIDs[id]
						if !found {
							return nil, snapshotAcceptedError("验收证据引用不在快照中")
						}
						next = append(next, mapped)
					}
					entry["evidence_ids"] = next
				}
			}
			return json.Marshal(list)
		}
		results, err := remapEvidence(run.Results)
		if err != nil {
			return err
		}
		var snapshot map[string]any
		if len(run.Snapshot) == 0 {
			return snapshotAcceptedError("验收快照结构无效")
		}
		if json.Unmarshal(run.Snapshot, &snapshot) != nil {
			return snapshotAcceptedError("验收快照结构无效")
		}
		if criteria, ok := snapshot["criteria"].([]any); ok {
			for _, item := range criteria {
				criterion, _ := item.(map[string]any)
				if ids, ok := criterion["reference_asset_ids"].([]any); ok {
					next := []any{}
					for _, identity := range ids {
						mapped, err := mapAsset(identity, assets)
						if err != nil {
							return err
						}
						next = append(next, mapped)
						if value, ok := mapped.(string); ok && value != "" {
							assetRefs[value] = true
						}
					}
					criterion["reference_asset_ids"] = next
				}
			}
		}
		if outputObject, ok := snapshot["output"].(map[string]any); ok {
			outputObject["id"] = output
			if outputObject["asset_id"] != nil {
				mapped, err := mapAsset(outputObject["asset_id"], assets)
				if err != nil {
					return err
				}
				outputObject["asset_id"] = mapped
				if value, ok := mapped.(string); ok && value != "" {
					assetRefs[value] = true
				}
			}
		}
		if inputs, ok := snapshot["inputs"].(map[string]any); ok {
			if list, ok := inputs["assets"].([]any); ok {
				for _, item := range list {
					entry, _ := item.(map[string]any)
					if entry["asset_id"] != nil {
						mapped, err := mapAsset(entry["asset_id"], assets)
						if err != nil {
							return err
						}
						entry["asset_id"] = mapped
						if value, ok := mapped.(string); ok && value != "" {
							assetRefs[value] = true
						}
					}
				}
			}
			if list, ok := inputs["provenance"].([]any); ok {
				for _, item := range list {
					entry, _ := item.(map[string]any)
					for key, mapping := range map[string]map[string]string{"asset_id": assets, "node_id": nodes, "output_id": outputs} {
						if id, _ := entry[key].(string); id != "" {
							mapped, found := mapping[id]
							if !found {
								return snapshotAcceptedError("验收引用不在快照中")
							}
							entry[key] = mapped
						}
					}
				}
			}
		}
		snapshot["executor"] = map[string]any{}
		checkResults, err := remapEvidence(json.RawMessage(snapshotJSON(snapshot["check_results"])))
		if err != nil {
			return err
		}
		var checkList []any
		if checkResults != nil && json.Unmarshal(checkResults, &checkList) == nil {
			snapshot["check_results"] = checkList
		}
		execution := map[string]any{}
		if len(run.ExecutionResult) > 0 && string(run.ExecutionResult) != "null" {
			if json.Unmarshal(run.ExecutionResult, &execution) != nil {
				return snapshotAcceptedError("验收执行结果无效")
			}
		}
		if report, ok := execution["report"].(map[string]any); ok {
			if findings, ok := report["findings"].([]any); ok {
				for _, item := range findings {
					finding, _ := item.(map[string]any)
					if ids, ok := finding["evidence_ids"].([]any); ok {
						next := []any{}
						for _, identity := range ids {
							id, _ := identity.(string)
							mapped, found := evidenceIDs[id]
							if !found {
								return snapshotAcceptedError("验收证据引用不在快照中")
							}
							next = append(next, mapped)
						}
						finding["evidence_ids"] = next
					}
				}
			}
		}
		if resultsObject, ok := execution["results"].(map[string]any); ok {
			if list, ok := resultsObject["results"].([]any); ok {
				for _, item := range list {
					finding, _ := item.(map[string]any)
					if ids, ok := finding["evidence_ids"].([]any); ok {
						next := []any{}
						for _, identity := range ids {
							id, _ := identity.(string)
							mapped, found := evidenceIDs[id]
							if !found {
								return snapshotAcceptedError("验收证据引用不在快照中")
							}
							next = append(next, mapped)
						}
						finding["evidence_ids"] = next
					}
				}
			}
		}
		snapshotRaw, _ := json.Marshal(snapshot)
		executionRaw, _ := json.Marshal(execution)
		status := "failed"
		if run.Status == "completed" {
			status = "completed"
		}
		scheme := "legacy"
		if run.SchemeID != nil && *run.SchemeID != "" {
			scheme = *run.SchemeID
		}
		var previous any
		if run.PreviousRunID != nil {
			next, found := runIDs[*run.PreviousRunID]
			if !found {
				return snapshotAcceptedError("验收记录引用不在快照中")
			}
			previous = next
		}
		id := runIDs[run.ID]
		decisions := run.Decisions
		if len(decisions) == 0 {
			decisions = json.RawMessage(`[]`)
		}
		if err := operations.RequireProjectInsert(tx.ExecContext(ctx, `INSERT INTO visual_acceptance_runs(id,owner_user_id,project_id,node_id,output_id,standard_id,previous_run_id,request_id,fingerprint,model_id,scheme_id,execution_result,status,decision,snapshot,results,evidence,decisions,error_message,revision,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,NULL,?,?,?,?,?,?,?,?,NULL,0,?,?)`, id, owner, projectID, node, output, standardID, previous, uuid.NewString(), "snapshot", scheme, string(executionRaw), status, "historical", string(snapshotRaw), string(results), string(evidence), string(decisions), now, now)); err != nil {
			return err
		}
		for _, asset := range project.AcceptanceAssets(snapshotRaw) {
			assetRefs[asset] = true
		}
		for asset := range assetRefs {
			if err := insertSnapshotAcceptanceAsset(ctx, tx, id, asset, projectID); err != nil {
				return err
			}
		}
	}
	for _, repair := range value.Repairs {
		run, found := runIDs[repair.RunID]
		if !found || strings.TrimSpace(repair.Text) == "" || len([]rune(repair.Text)) > 6000 {
			return snapshotAcceptedError("返修草稿无效")
		}
		if err := operations.RequireProjectInsert(tx.ExecContext(ctx, `INSERT INTO visual_acceptance_repair_drafts(id,owner_user_id,project_id,run_id,text,revision) VALUES(?,?,?,?,?,0)`, uuid.NewString(), owner, projectID, run, repair.Text)); err != nil {
			return err
		}
	}
	return nil
}

// The primary key omits project_id. An ignored insert is idempotent only
// if the same standard version or run already retains this asset here.
func insertSnapshotAcceptanceAsset(ctx context.Context, tx *sql.Tx, ownerID, assetID, projectID string) error {
	result, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO visual_acceptance_asset_references(owner_id,asset_id,project_id) VALUES(?,?,?)`, ownerID, assetID, projectID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 1 {
		return err
	}
	if count == 0 {
		var linked bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM visual_acceptance_asset_references WHERE owner_id=? AND asset_id=? AND project_id=?)`, ownerID, assetID, projectID).Scan(&linked); err != nil {
			return err
		}
		if linked {
			return nil
		}
	}
	return operations.RequireProjectInsert(result, nil)
}

func snapshotJSON(value any) []byte {
	raw, err := json.Marshal(value)
	if err != nil {
		return []byte(`[]`)
	}
	return raw
}
