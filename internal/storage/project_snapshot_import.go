package storage

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assetapi"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

type SnapshotWarning struct {
	Code    string `json:"code"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

type snapshotImportReceipt struct {
	ProjectID        string            `json:"project_id"`
	Warnings         []SnapshotWarning `json:"warnings"`
	ReferenceRequest string            `json:"reference_request,omitempty"`
}

// The project, receipt and reference decision commit together. An interrupted
// delivery can be finished by replaying that decision, without rebuilding the
// project or replacing later edits. Older receipts have no delivery request.
func (s ProjectSnapshots) finishImport(ctx context.Context, owner string, receipt snapshotImportReceipt, fresh func(context.Context) error) (project.Project, []SnapshotWarning, error) {
	if receipt.ReferenceRequest != "" {
		if err := s.Projects.References.Deliver(ctx, owner, receipt.ReferenceRequest); err != nil {
			return project.Project{}, nil, fault.New(503, "retention_unconfirmed", "项目已保存，素材引用仍待核对，请使用同一工程包重试")
		}
	}
	value, err := s.Projects.Get(ctx, owner, receipt.ProjectID)
	if err != nil {
		var problem *fault.Error
		if errors.As(err, &problem) && problem.Status == 404 {
			return project.Project{}, nil, fault.New(409, "snapshot_import_unavailable", "此前导入的项目已不存在")
		}
		return project.Project{}, nil, err
	}
	if err := fresh(ctx); err != nil {
		return project.Project{}, nil, err
	}
	return value, receipt.Warnings, nil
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
	Acceptance json.RawMessage       `json:"acceptance"`
	Assets     []snapshotAssetRecord `json:"assets"`
	Folders    []projectFolderRecord `json:"folders"`
}

// Validate the complete inventory before reserving an import or creating a
// visible project. A duplicate row must not conceal an unrelated ZIP member.
func (p snapshotImportPayload) validateFiles(archive *projectarchive.Archive) ([]projectFolderRecord, error) {
	folders, err := orderedFolders(p.Folders)
	if err != nil {
		return nil, snapshotAcceptedError(err.Error())
	}
	if len(p.Assets) != len(archive.Manifest.Assets) {
		return nil, snapshotAcceptedError("项目素材记录与快照清单不一致")
	}
	available := make(map[string]bool, len(folders))
	for i, f := range folders {
		folders[i].Name = strings.TrimSpace(f.Name)
		available[f.ID] = true
	}
	seen := make(map[string]bool, len(p.Assets))
	for _, r := range p.Assets {
		asset, ok := archive.Asset(r.ID)
		if !ok || seen[r.ID] || asset.Bytes != r.Bytes || r.MIME == "" || !projectarchive.ValidMediaKind(r.Kind) {
			return nil, snapshotAcceptedError("视觉项目快照素材描述无效")
		}
		if r.FolderID != nil && !available[*r.FolderID] {
			return nil, snapshotAcceptedError("视觉项目素材引用的文件夹不存在")
		}
		seen[r.ID] = true
	}
	return folders, nil
}

func (s ProjectSnapshots) Import(ctx context.Context, owner string, input *os.File, fresh func(context.Context) error) (project.Project, []SnapshotWarning, error) {
	var zero project.Project
	if s.Projects == nil || s.Files == nil || s.Files.Originals == nil || s.Files.DB == nil || s.Projects.References == nil {
		return zero, nil, fault.New(503, "snapshot_unavailable", "项目快照组件尚未连接")
	}
	if fresh == nil {
		return zero, nil, fault.New(503, "project_authorization_unavailable", "项目导入授权不可用")
	}
	if err := fresh(ctx); err != nil {
		return zero, nil, err
	}
	archive, sha, err := projectarchive.OpenFile(ctx, input, "visual-workshop")
	if err != nil {
		return zero, nil, err
	}
	var payload snapshotImportPayload
	if err := json.Unmarshal(archive.Project, &payload); err != nil {
		return zero, nil, snapshotAcceptedError("project.json 不是受支持的视觉工坊快照")
	}
	title, err := project.CleanTitle(payload.Project.Title)
	if err != nil {
		return zero, nil, err
	}
	if payload.SchemaVersion != 1 || !slicesKind(payload.Project.Kind) || (payload.Project.Status != "draft" && payload.Project.Status != "completed") {
		return zero, nil, snapshotAcceptedError("视觉工坊项目类型或状态无效")
	}
	canvas, err := payload.validateSnapshot()
	if err != nil {
		return zero, nil, err
	}
	scope := operations.Scope{
		Owner: owner, Kind: "visual", Resource: "snapshot-import",
		Request: digest("visual-snapshot-import:" + sha), Fingerprint: sha,
	}
	projectID := uuid.NewSHA1(uuid.NameSpaceURL, []byte("visual-snapshot\x00"+owner+"\x00"+sha)).String()
	unlock, err := s.Projects.replicaWrites.Lock(ctx, owner, projectID)
	if err != nil {
		return zero, nil, err
	}
	defer unlock()
	if err := fresh(ctx); err != nil {
		return zero, nil, err
	}
	replay := operations.AuthorizedReplay(ctx, scope, fresh, operations.Lookup)
	if previous, found, err := replay(s.Projects.db); err != nil {
		return zero, nil, err
	} else if found {
		var receipt snapshotImportReceipt
		if json.Unmarshal(previous, &receipt) != nil || receipt.ProjectID != projectID {
			return zero, nil, fault.New(409, "snapshot_import_unconfirmed", "同一工程包存在未核对的导入回执")
		}
		return s.finishImport(ctx, owner, receipt, fresh)
	}
	folders, err := payload.validateFiles(archive)
	if err != nil {
		return zero, nil, err
	}
	// The visual importer creates its project before attaching originals. Reject
	// damaged bytes before that point, without keeping all members on disk.
	for _, a := range payload.Assets {
		if err := archive.Copy(ctx, a.ID, io.Discard); err != nil {
			return zero, nil, err
		}
	}
	if err := fresh(ctx); err != nil {
		return zero, nil, err
	}
	if err := operations.Reserve(ctx, s.Projects.db, scope); err != nil {
		return zero, nil, err
	}
	if err := s.Projects.ensureReplica(ctx, owner, projectID, title, payload.Project.Kind, payload.Project.Status, fresh); err != nil {
		return zero, nil, err
	}
	if len(payload.Assets) > 0 {
		if err := s.Projects.prepareCanvasUploads(ctx, owner, projectID); err != nil {
			return zero, nil, err
		}
	}
	folderIDs, err := s.Files.restoreProjectFolders(ctx, owner, projectID, "visual-snapshot-folder\x00"+owner+"\x00"+sha, folders)
	if err != nil {
		return zero, nil, err
	}
	assetIDs, err := s.importSnapshotAssets(ctx, owner, projectID, sha, archive, payload.Assets, folderIDs, fresh)
	if err != nil {
		return zero, nil, err
	}
	prepared, err := s.Projects.prepareNewCanvas(ctx, owner, projectID, sortedValues(assetIDs))
	if err != nil {
		return zero, nil, err
	}
	receipt, err := s.writeSnapshotProject(ctx, projectID, payload, canvas, assetIDs, prepared, scope, fresh)
	if err != nil {
		s.Projects.References.AbortOnError(err, prepared)
		return zero, nil, err
	}
	return s.finishImport(ctx, owner, receipt, fresh)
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

func (s ProjectSnapshots) importSnapshotAssets(ctx context.Context, owner, projectID, sha string, archive *projectarchive.Archive, records []snapshotAssetRecord, folders map[string]string, fresh func(context.Context) error) (map[string]string, error) {
	mapping := map[string]string{}
	for _, record := range records {
		var folder *string
		if record.FolderID != nil {
			next := folders[*record.FolderID]
			folder = &next
		}
		staged, err := archive.StageAsset(ctx, s.Temporary, record.ID)
		if err != nil {
			return nil, err
		}
		uploaded, err := s.Files.UploadProject(ctx, owner, projectID, assetUpload(record, folder, sha, staged), fresh)
		projectarchive.Discard(staged)
		if err != nil {
			return nil, err
		}
		if uploaded.ByteSize != record.Bytes || uploaded.Kind != record.Kind {
			return nil, snapshotAcceptedError("工程包素材回执不符")
		}
		mapping[record.ID] = uploaded.ID
	}
	return mapping, nil
}

func assetUpload(record snapshotAssetRecord, folder *string, sha string, source *os.File) assetapi.ProjectUpload {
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
