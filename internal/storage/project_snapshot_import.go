package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assetapi"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

type SnapshotWarning struct {
	Code    string `json:"code"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

type snapshotImportPayload struct {
	SchemaVersion int `json:"schema_version"`
	Project       struct {
		Title  string `json:"title"`
		Kind   string `json:"kind"`
		Status string `json:"status"`
	} `json:"project"`
	Canvas struct {
		Nodes      json.RawMessage `json:"nodes"`
		Edges      json.RawMessage `json:"edges"`
		Groups     json.RawMessage `json:"groups"`
		Categories json.RawMessage `json:"categories"`
	} `json:"canvas"`
	Outputs         []json.RawMessage `json:"outputs"`
	PrevisScenes    []json.RawMessage `json:"previs_scenes"`
	PrevisSceneIDs  []string          `json:"previs_scene_ids"`
	ProjectSettings []json.RawMessage `json:"project_settings"`
	Script          *struct {
		Episodes json.RawMessage `json:"episodes"`
		Revision int64           `json:"revision"`
	} `json:"script"`
	Storyboard *struct {
		Shots    json.RawMessage `json:"shots"`
		Revision int64           `json:"revision"`
	} `json:"storyboard"`
	Acceptance json.RawMessage `json:"acceptance"`
	Assets     []struct {
		ID               string  `json:"id"`
		OriginalFilename string  `json:"original_filename"`
		DisplayName      string  `json:"display_name"`
		Kind             string  `json:"media_kind"`
		MIME             string  `json:"mime_type"`
		Bytes            int64   `json:"byte_size"`
		FolderID         *string `json:"folder_id"`
	} `json:"assets"`
	Folders []struct {
		ID     string  `json:"id"`
		Parent *string `json:"parent_id"`
		Name   string  `json:"name"`
	} `json:"folders"`
}

func snapshotInvalid(message string) error {
	return fault.New(422, "invalid_project_snapshot", message)
}

func fileSHA(ctx context.Context, input *os.File) (string, error) {
	if _, err := input.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, input); err != nil {
		return "", err
	}
	if _, err := input.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func orderedFolders(items []struct {
	ID     string  `json:"id"`
	Parent *string `json:"parent_id"`
	Name   string  `json:"name"`
}) ([]int, error) {
	byID := map[string]int{}
	for index, item := range items {
		name := strings.TrimSpace(item.Name)
		if item.ID == "" || byID[item.ID] != 0 || len([]rune(name)) < 1 || len([]rune(name)) > 120 {
			return nil, snapshotInvalid("视觉项目文件夹结构无效")
		}
		byID[item.ID] = index + 1
	}
	order := []int{}
	emitted := map[string]bool{}
	for len(order) < len(items) {
		progress := false
		for index, item := range items {
			if emitted[item.ID] {
				continue
			}
			if item.Parent != nil {
				if byID[*item.Parent] == 0 {
					return nil, snapshotInvalid("视觉项目文件夹父级不存在")
				}
				if !emitted[*item.Parent] {
					continue
				}
			}
			order = append(order, index)
			emitted[item.ID] = true
			progress = true
		}
		if !progress {
			return nil, snapshotInvalid("视觉项目文件夹不能形成循环")
		}
	}
	return order, nil
}

func (s ProjectSnapshots) Import(ctx context.Context, owner string, input *os.File, fresh func(context.Context) error) (project.Project, []SnapshotWarning, error) {
	var zero project.Project
	if s.Projects == nil || s.Files == nil || s.Files.Originals == nil || s.Files.DB == nil || s.Projects.References == nil {
		return zero, nil, fault.New(503, "snapshot_unavailable", "项目快照组件尚未连接")
	}
	if fresh == nil {
		fresh = func(context.Context) error { return nil }
	}
	if err := fresh(ctx); err != nil {
		return zero, nil, err
	}
	info, err := input.Stat()
	if err != nil {
		return zero, nil, err
	}
	sha, err := fileSHA(ctx, input)
	if err != nil {
		return zero, nil, err
	}
	archive, err := projectarchive.Open(ctx, input, info.Size(), "visual-workshop", projectarchive.DefaultLimits())
	if err != nil {
		return zero, nil, err
	}
	var payload snapshotImportPayload
	if err := json.Unmarshal(archive.Project, &payload); err != nil {
		return zero, nil, snapshotInvalid("project.json 不是受支持的视觉工坊快照")
	}
	title, err := project.CleanTitle(payload.Project.Title)
	if err != nil {
		return zero, nil, err
	}
	if payload.SchemaVersion != 1 || !slicesKind(payload.Project.Kind) || (payload.Project.Status != "draft" && payload.Project.Status != "completed") {
		return zero, nil, snapshotInvalid("视觉工坊项目类型或状态无效")
	}
	canvas, err := s.validateSnapshot(payload)
	if err != nil {
		return zero, nil, err
	}
	scope := operations.Scope{
		Owner: owner, Kind: "visual", Resource: "snapshot-import",
		Request: digest("visual-snapshot-import:" + sha), Fingerprint: sha,
	}
	if previous, found, err := operations.Lookup(ctx, s.Projects.db, scope); err != nil {
		return zero, nil, err
	} else if found {
		var receipt struct {
			ProjectID string            `json:"project_id"`
			Warnings  []SnapshotWarning `json:"warnings"`
		}
		if json.Unmarshal(previous, &receipt) != nil || receipt.ProjectID == "" {
			return zero, nil, fault.New(409, "snapshot_import_unconfirmed", "同一工程包存在未核对的导入回执")
		}
		value, err := s.Projects.Get(ctx, owner, receipt.ProjectID)
		if err != nil {
			return zero, nil, fault.New(409, "snapshot_import_unavailable", "此前导入的项目已不存在")
		}
		return value, receipt.Warnings, nil
	}
	if err := operations.Reserve(ctx, s.Projects.db, scope); err != nil {
		return zero, nil, err
	}
	projectID := uuid.NewSHA1(uuid.NameSpaceURL, []byte("visual-snapshot\x00"+owner+"\x00"+sha)).String()
	if err := s.ensureSnapshotProject(ctx, owner, projectID, title, payload.Project.Kind, payload.Project.Status); err != nil {
		return zero, nil, err
	}
	initial, err := s.prepareSnapshotReferences(ctx, owner, projectID, -1, nil)
	if err != nil {
		return zero, nil, err
	}
	abort := func() { s.Projects.abort(initial) }
	folderIDs, err := s.importSnapshotFolders(ctx, owner, projectID, sha, payload.Folders)
	if err != nil {
		abort()
		return zero, nil, err
	}
	assetIDs, err := s.importSnapshotAssets(ctx, owner, projectID, sha, archive, payload.Assets, folderIDs, fresh)
	if err != nil {
		abort()
		return zero, nil, err
	}
	prepared, err := s.prepareSnapshotReferences(ctx, owner, projectID, 0, sortedValues(assetIDs))
	if err != nil {
		abort()
		return zero, nil, err
	}
	warnings := []SnapshotWarning{}
	value, err := s.writeSnapshotProject(ctx, owner, projectID, sha, payload, canvas, assetIDs, prepared, scope, &warnings)
	if err != nil {
		s.Projects.abort(prepared)
		abort()
		return zero, nil, err
	}
	if err := s.Projects.References.Deliver(ctx, owner, prepared.RequestID); err != nil {
		return zero, nil, err
	}
	if err := fresh(ctx); err != nil {
		return zero, nil, err
	}
	return value, warnings, nil
}

func slicesKind(kind string) bool {
	return kind == "image" || kind == "video" || kind == "canvas"
}

func sortedValues(mapping map[string]string) []string {
	out := make([]string, 0, len(mapping))
	for _, value := range mapping {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func (s ProjectSnapshots) prepareSnapshotReferences(ctx context.Context, owner, projectID string, expected int64, ids []string) (retention.Prepared, error) {
	if expected < 0 {
		var exists int
		if err := s.Files.DB.QueryRowContext(ctx, `SELECT count(*) FROM asset_reference_sets WHERE owner_user_id=? AND service_id='visual' AND resource_kind='canvas' AND resource_id=?`, owner, projectID).Scan(&exists); err != nil {
			return retention.Prepared{}, err
		}
		if exists > 0 {
			return retention.Prepared{}, nil
		}
	}
	return s.Projects.References.Prepare(ctx, owner, assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "canvas", ResourceID: projectID, Expected: expected, Assets: ids})
}

func (s ProjectSnapshots) ensureSnapshotProject(ctx context.Context, owner, projectID, title, kind, status string) error {
	var exists int
	if err := s.Projects.db.QueryRowContext(ctx, `SELECT count(*) FROM visual_workshop_projects WHERE owner_user_id=? AND id=?`, owner, projectID).Scan(&exists); err != nil {
		return err
	}
	if exists > 0 {
		return nil
	}
	now := stamp()
	return sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO visual_workshop_projects(id,owner_user_id,title,kind,status,is_official,revision,created_at,updated_at) VALUES(?,?,?,?,?,0,0,?,?)`, projectID, owner, title, kind, status, now, now); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO visual_canvas_documents(project_id,nodes,edges,categories,groups,project_card_ids,revision,updated_at) VALUES(?,'[]','[]','[]','[]','[]',0,?)`, projectID, now)
		return err
	})
}

func (s ProjectSnapshots) importSnapshotFolders(ctx context.Context, owner, projectID, sha string, folders []struct {
	ID     string  `json:"id"`
	Parent *string `json:"parent_id"`
	Name   string  `json:"name"`
}) (map[string]string, error) {
	order, err := orderedFolders(folders)
	if err != nil {
		return nil, err
	}
	mapping := map[string]string{}
	for _, index := range order {
		folder := folders[index]
		next := uuid.NewSHA1(uuid.NameSpaceURL, []byte("visual-snapshot-folder\x00"+owner+"\x00"+sha+"\x00"+folder.ID)).String()
		var parent any
		if folder.Parent != nil {
			parent = mapping[*folder.Parent]
		}
		now := stamp()
		if _, err := s.Files.DB.ExecContext(ctx, `INSERT OR IGNORE INTO visual_asset_folders(id,owner_user_id,project_id,parent_id,name,revision,created_at,updated_at) VALUES(?,?,?,?,?,0,?,?)`, next, owner, projectID, parent, strings.TrimSpace(folder.Name), now, now); err != nil {
			return nil, err
		}
		mapping[folder.ID] = next
	}
	return mapping, nil
}

func (s ProjectSnapshots) importSnapshotAssets(ctx context.Context, owner, projectID, sha string, archive *projectarchive.Archive, records []struct {
	ID               string  `json:"id"`
	OriginalFilename string  `json:"original_filename"`
	DisplayName      string  `json:"display_name"`
	Kind             string  `json:"media_kind"`
	MIME             string  `json:"mime_type"`
	Bytes            int64   `json:"byte_size"`
	FolderID         *string `json:"folder_id"`
}, folders map[string]string, fresh func(context.Context) error) (map[string]string, error) {
	descriptors := map[string]projectarchive.Asset{}
	for _, item := range archive.Manifest.Assets {
		descriptors[item.ID] = item
	}
	if len(records) != len(descriptors) {
		return nil, snapshotInvalid("项目素材记录与快照清单不一致")
	}
	mapping := map[string]string{}
	for _, record := range records {
		descriptor, ok := descriptors[record.ID]
		if !ok || descriptor.Bytes != record.Bytes || record.Bytes < 1 || record.ID == "" || record.MIME == "" {
			return nil, snapshotInvalid("视觉项目快照素材描述无效")
		}
		if !strings.Contains("|image|video|audio|font|document|", "|"+record.Kind+"|") {
			return nil, snapshotInvalid("视觉项目快照素材类型无效")
		}
		var folder *string
		if record.FolderID != nil {
			next, ok := folders[*record.FolderID]
			if !ok {
				return nil, snapshotInvalid("视觉项目素材引用的文件夹不存在")
			}
			folder = &next
		}
		staged, err := os.CreateTemp(s.Temporary, "visual-snapshot-asset-")
		if err != nil {
			return nil, err
		}
		staged.Chmod(0600)
		if err := archive.Copy(ctx, record.ID, staged); err != nil {
			staged.Close()
			os.Remove(staged.Name())
			return nil, err
		}
		if err := staged.Sync(); err != nil {
			staged.Close()
			os.Remove(staged.Name())
			return nil, err
		}
		if _, err := staged.Seek(0, io.SeekStart); err != nil {
			staged.Close()
			os.Remove(staged.Name())
			return nil, err
		}
		uploaded, err := s.Files.UploadProject(ctx, owner, projectID, assetUpload(record, folder, sha, staged), fresh)
		staged.Close()
		os.Remove(staged.Name())
		if err != nil {
			return nil, err
		}
		if uploaded.ByteSize != record.Bytes || uploaded.Kind != record.Kind {
			return nil, snapshotInvalid("工程包素材回执不符")
		}
		mapping[record.ID] = uploaded.ID
	}
	return mapping, nil
}

func assetUpload(record struct {
	ID               string  `json:"id"`
	OriginalFilename string  `json:"original_filename"`
	DisplayName      string  `json:"display_name"`
	Kind             string  `json:"media_kind"`
	MIME             string  `json:"mime_type"`
	Bytes            int64   `json:"byte_size"`
	FolderID         *string `json:"folder_id"`
}, folder *string, sha string, source *os.File) assetapi.ProjectUpload {
	return assetapi.ProjectUpload{
		RequestID:   uuid.NewSHA1(uuid.NameSpaceURL, []byte("visual-snapshot-asset\x00"+sha+"\x00"+record.ID)).String(),
		Filename:    record.OriginalFilename,
		MIME:        record.MIME,
		DisplayName: record.DisplayName,
		FolderID:    folder,
		Source:      source,
		ByteSize:    record.Bytes,
		MaxBytes:    record.Bytes,
	}
}
