package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"sort"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

type ProjectSnapshots struct {
	Projects  *Projects
	Files     *ProjectFiles
	Temporary string
}

type snapshotAssetRecord struct {
	ID               string  `json:"id"`
	OriginalFilename string  `json:"original_filename"`
	DisplayName      string  `json:"display_name"`
	Kind             string  `json:"media_kind"`
	MIME             string  `json:"mime_type"`
	Bytes            int64   `json:"byte_size"`
	FolderID         *string `json:"folder_id"`
	Revision         int64   `json:"-"`
}

type snapshotFolderRecord struct {
	ID     string  `json:"id"`
	Parent *string `json:"parent_id"`
	Name   string  `json:"name"`
}

func (s ProjectSnapshots) Export(ctx context.Context, owner, projectID string, fresh func(context.Context) error) (*os.File, string, error) {
	if s.Projects == nil || s.Files == nil || s.Files.Originals == nil || s.Files.DB == nil {
		return nil, "", fault.New(503, "snapshot_unavailable", "项目快照组件尚未连接")
	}
	if fresh == nil {
		fresh = func(context.Context) error { return nil }
	}
	if err := fresh(ctx); err != nil {
		return nil, "", err
	}
	value, err := s.Projects.Get(ctx, owner, projectID)
	if err != nil {
		return nil, "", err
	}
	canvas, err := s.Projects.Canvas(ctx, owner, projectID)
	if err != nil {
		return nil, "", err
	}
	payload := map[string]any{"schema_version": 1}
	payload["project"] = map[string]any{"title": value.Title, "kind": value.Kind, "status": value.Status}
	payload["canvas"] = map[string]any{"nodes": canvas.Nodes, "edges": canvas.Edges, "groups": canvas.Groups, "categories": canvas.Categories}
	settings, err := s.Projects.Settings(ctx, owner, projectID)
	if err != nil {
		return nil, "", err
	}
	payload["project_settings"] = settings
	script, scriptRevision, err := s.snapshotScript(ctx, projectID)
	if err != nil {
		return nil, "", err
	}
	if script != nil {
		payload["script"] = map[string]any{"episodes": script, "revision": scriptRevision}
	}
	storyboard, storyboardRevision, err := s.snapshotStoryboard(ctx, projectID)
	if err != nil {
		return nil, "", err
	}
	if storyboard != nil {
		payload["storyboard"] = map[string]any{"shots": storyboard, "revision": storyboardRevision}
	}
	links, err := s.snapshotCreationLinks(ctx, projectID)
	if err != nil {
		return nil, "", err
	}
	if links != nil {
		payload["creation_links"] = links
	}
	sceneCreates, sceneIDs, err := s.snapshotScenes(ctx, projectID)
	if err != nil {
		return nil, "", err
	}
	payload["previs_scene_ids"] = sceneIDs
	payload["previs_scenes"] = sceneCreates
	outputs, err := s.snapshotOutputs(ctx, owner, projectID, canvas)
	if err != nil {
		return nil, "", err
	}
	payload["outputs"] = outputs
	acceptance, err := s.snapshotAcceptance(ctx, projectID)
	if err != nil {
		return nil, "", err
	}
	if acceptance != nil {
		payload["acceptance"] = acceptance
	}
	folders, err := s.snapshotFolders(ctx, owner, projectID)
	if err != nil {
		return nil, "", err
	}
	records, sources, err := s.snapshotAssets(ctx, owner, projectID)
	if err != nil {
		return nil, "", err
	}
	payload["folders"] = folders
	payload["assets"] = records
	references, err := s.snapshotModelReferences(ctx, owner, projectID)
	if err != nil {
		return nil, "", err
	}
	payload["model_references"] = references
	projectRaw, err := json.Marshal(payload)
	if err != nil {
		return nil, "", err
	}
	provenance, err := json.Marshal(value)
	if err != nil {
		return nil, "", err
	}
	root, err := privatefile.CheckRoot(s.Temporary)
	if err != nil {
		return nil, "", err
	}
	file, err := os.CreateTemp(root, "visual-snapshot-export-")
	if err != nil {
		return nil, "", err
	}
	file.Chmod(0600)
	complete := false
	defer func() {
		if !complete {
			file.Close()
			os.Remove(file.Name())
		}
	}()
	if _, err := projectarchive.Export(ctx, file, "visual-workshop", provenance, projectRaw, sources, projectarchive.DefaultLimits()); err != nil {
		return nil, "", err
	}
	if err := fresh(ctx); err != nil {
		return nil, "", err
	}
	current, err := s.Projects.Get(ctx, owner, projectID)
	if err != nil {
		return nil, "", err
	}
	if current.Revision != value.Revision || current.Updated != value.Updated {
		return nil, "", fault.New(409, "snapshot_source_changed", "导出期间项目已变化")
	}
	if _, err := file.Seek(0, 0); err != nil {
		return nil, "", err
	}
	complete = true
	return file, projectarchive.DownloadName(value.Title, "visual-workshop"), nil
}

func (s ProjectSnapshots) snapshotScript(ctx context.Context, projectID string) (json.RawMessage, int64, error) {
	var episodes sql.NullString
	var revision int64
	err := s.Projects.db.QueryRowContext(ctx, `SELECT episodes,revision FROM visual_scripts WHERE project_id=?`, projectID).Scan(&episodes, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	return json.RawMessage(episodes.String), revision, nil
}

func (s ProjectSnapshots) snapshotStoryboard(ctx context.Context, projectID string) (json.RawMessage, int64, error) {
	var shots sql.NullString
	var revision int64
	err := s.Projects.db.QueryRowContext(ctx, `SELECT shots,revision FROM visual_storyboards WHERE project_id=?`, projectID).Scan(&shots, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	return json.RawMessage(shots.String), revision, nil
}

func (s ProjectSnapshots) snapshotCreationLinks(ctx context.Context, projectID string) (map[string]any, error) {
	var scenes, objects string
	var revision int64
	err := s.Projects.db.QueryRowContext(ctx, `SELECT scenes,objects,revision FROM visual_creation_links WHERE project_id=?`, projectID).Scan(&scenes, &objects, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"scenes": json.RawMessage(scenes), "objects": json.RawMessage(objects), "revision": revision}, nil
}

func (s ProjectSnapshots) snapshotScenes(ctx context.Context, projectID string) ([]map[string]any, []string, error) {
	rows, err := s.Projects.db.QueryContext(ctx, `SELECT id,title,format_version,document,script_source FROM visual_previs_scenes WHERE project_id=? ORDER BY created_at,id`, projectID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	creates := []map[string]any{}
	ids := []string{}
	for rows.Next() {
		var id, title, document string
		var format int
		var source sql.NullString
		if err := rows.Scan(&id, &title, &format, &document, &source); err != nil {
			return nil, nil, err
		}
		item := map[string]any{"title": title, "format_version": format, "document": json.RawMessage(document)}
		if source.Valid && source.String != "" {
			item["script_source"] = json.RawMessage(source.String)
		} else {
			item["script_source"] = nil
		}
		creates = append(creates, item)
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return creates, ids, nil
}

func (s ProjectSnapshots) snapshotOutputs(ctx context.Context, owner, projectID string, canvas project.Canvas) ([]json.RawMessage, error) {
	var nodes []entityedit.Item
	if err := json.Unmarshal(canvas.Nodes, &nodes); err != nil {
		return nil, err
	}
	rows, err := s.Projects.rowsJSON(ctx, `SELECT `+outputColumns+` FROM visual_node_outputs WHERE project_id=? ORDER BY node_id,version`, outputJSON, projectID)
	if err != nil {
		return nil, err
	}
	byNode := map[string][]map[string]any{}
	order := []string{}
	for _, row := range rows {
		node := text(row["node_id"])
		if _, ok := byNode[node]; !ok {
			order = append(order, node)
		}
		byNode[node] = append(byNode[node], row)
	}
	out := []json.RawMessage{}
	for _, nodeID := range order {
		var node entityedit.Item
		for _, candidate := range nodes {
			if entityedit.ID(candidate) == nodeID {
				node = candidate
				break
			}
		}
		if node == nil {
			continue
		}
		items, err := s.Projects.outputReads(ctx, projectID, node, byNode[nodeID])
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	return out, nil
}

func (s ProjectSnapshots) snapshotAcceptance(ctx context.Context, projectID string) (map[string]any, error) {
	out := map[string]any{"format_version": 2}
	var draft sql.NullString
	var publishedVersion int64
	err := s.Projects.db.QueryRowContext(ctx, `SELECT draft,published_version FROM visual_acceptance_standards WHERE project_id=?`, projectID).Scan(&draft, &publishedVersion)
	if errors.Is(err, sql.ErrNoRows) {
		publishedVersion = 0
	} else if err != nil {
		return nil, err
	}
	bindings, err := s.Projects.rowsJSON(ctx, `SELECT node_id,scheme_id FROM visual_node_acceptance_bindings WHERE project_id=? ORDER BY node_id`, nil, projectID)
	if err != nil {
		return nil, err
	}
	versions, err := s.Projects.rowsJSON(ctx, `SELECT id,version,document FROM visual_acceptance_standard_versions WHERE project_id=? ORDER BY version`, map[string]bool{"document": true}, projectID)
	if err != nil {
		return nil, err
	}
	runs, err := s.Projects.rowsJSON(ctx, `SELECT id,node_id,output_id,standard_id,previous_run_id,snapshot,results,evidence,decisions,status,scheme_id,execution_result FROM visual_acceptance_runs WHERE project_id=? ORDER BY created_at,id`, map[string]bool{"snapshot": true, "results": true, "evidence": true, "decisions": true, "execution_result": true}, projectID)
	if err != nil {
		return nil, err
	}
	repairs, err := s.Projects.rowsJSON(ctx, `SELECT run_id,text FROM visual_acceptance_repair_drafts WHERE project_id=? ORDER BY id`, nil, projectID)
	if err != nil {
		return nil, err
	}
	if draft.Valid && len(draft.String) > 0 {
		out["draft"] = json.RawMessage(draft.String)
	} else if len(runs) > 0 || len(bindings) > 0 {
		out["draft"] = map[string]any{"title": "历史标准", "criteria": []any{}, "node_ids": []any{}}
	} else {
		return nil, nil
	}
	out["required"] = false
	out["published_version"] = publishedVersion
	out["bindings"] = bindings
	out["versions"] = versions
	out["runs"] = runs
	out["repairs"] = repairs
	return out, nil
}

func (s ProjectSnapshots) snapshotFolders(ctx context.Context, owner, projectID string) ([]snapshotFolderRecord, error) {
	rows, err := s.Files.DB.QueryContext(ctx, `SELECT id,parent_id,name FROM visual_asset_folders WHERE owner_user_id=? AND project_id=? ORDER BY created_at,id`, owner, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []snapshotFolderRecord{}
	for rows.Next() {
		var item snapshotFolderRecord
		var parent sql.NullString
		if err := rows.Scan(&item.ID, &parent, &item.Name); err != nil {
			return nil, err
		}
		if parent.Valid {
			item.Parent = &parent.String
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s ProjectSnapshots) snapshotAssets(ctx context.Context, owner, projectID string) ([]snapshotAssetRecord, []projectarchive.Source, error) {
	items, err := s.Files.Originals.ProjectFiles(ctx, owner, projectID, assets.VisualProject)
	if err != nil {
		return nil, nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	records := []snapshotAssetRecord{}
	sources := []projectarchive.Source{}
	var total int64
	for _, item := range items {
		if item.OwnerID != owner || !item.ProjectID.Valid || item.ProjectID.String != projectID || item.GalgameProjectID.Valid || item.VideoProjectID.Valid || item.MotionProjectID.Valid {
			return nil, nil, fault.New(409, "snapshot_source_changed", "项目素材范围不符")
		}
		if item.ByteSize < 1 || item.ByteSize > projectarchive.DefaultLimits().Bytes-total {
			return nil, nil, fault.New(413, "snapshot_too_large", "项目快照超过大小限制")
		}
		total += item.ByteSize
		if len(records) >= projectarchive.DefaultLimits().Files-2 {
			return nil, nil, fault.New(413, "snapshot_too_many_files", "项目快照文件数量超过限制")
		}
		record := snapshotAssetRecord{ID: item.ID, OriginalFilename: item.OriginalFilename, DisplayName: item.DisplayName, Kind: item.Kind, MIME: item.MIMEType, Bytes: item.ByteSize, Revision: item.Revision}
		if item.FolderID.Valid {
			record.FolderID = &item.FolderID.String
		}
		expected := item
		records = append(records, record)
		sources = append(sources, projectarchive.Source{ID: item.ID, Bytes: item.ByteSize, Open: func(ctx context.Context) (*os.File, error) {
			content, current, err := s.Files.Originals.Content(ctx, owner, expected.ID)
			if err != nil {
				return nil, err
			}
			if current.Revision != expected.Revision || current.ByteSize != expected.ByteSize {
				content.Close()
				return nil, fault.New(409, "snapshot_source_changed", "项目素材已变化")
			}
			return content, nil
		}})
	}
	return records, sources, nil
}

func (s ProjectSnapshots) snapshotModelReferences(ctx context.Context, owner, projectID string) (map[string]any, error) {
	rows, err := s.Projects.db.QueryContext(ctx, `SELECT DISTINCT model_id,provider_kind,model_slug FROM visual_generation_tasks WHERE owner_user_id=? AND project_id=? AND model_id IS NOT NULL AND model_id!=''`, owner, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]any{}
	for rows.Next() {
		var id, kind, slug string
		if err := rows.Scan(&id, &kind, &slug); err != nil {
			return nil, err
		}
		if kind == "" || slug == "" {
			continue
		}
		out[id] = map[string]any{"provider_kind": kind, "model_slug": slug}
	}
	return out, rows.Err()
}
