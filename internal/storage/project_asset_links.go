package storage

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assetapi"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/google/uuid"
)

// ProjectAssetLinks places library originals into one project folder without
// copying them, and imports copies when the caller moves assets between projects.
type ProjectAssetLinks struct {
	DB       *sql.DB
	Projects *Projects
	Files    *ProjectFiles
}

type AssetReferenceInput struct {
	AssetID  string  `json:"asset_id"`
	FolderID *string `json:"folder_id"`
}

type AssetReferencePatch struct {
	Expected    int64   `json:"expected_revision"`
	DisplayName *string `json:"display_name"`
	FolderID    *string `json:"folder_id"`
	MoveToRoot  bool    `json:"move_to_root"`
}

type AssetImportInput struct {
	SourceScope     string   `json:"source_scope"`
	SourceProjectID *string  `json:"source_project_id"`
	AssetIDs        []string `json:"asset_ids"`
}

type assetLink struct {
	ID, ProjectID, AssetID string
	Folder                 sql.NullString
	DisplayName            string
	Revision               int64
	CreatedAt, UpdatedAt   string
}

func referenceName(display, original string) string {
	cleaned := textutil.Trim(display)
	ext := filepath.Ext(original)
	if ext == "" || len(cleaned) <= len(ext) {
		return cleaned
	}
	if strings.HasSuffix(strings.ToLower(cleaned), strings.ToLower(ext)) {
		if trimmed := textutil.Trim(cleaned[:len(cleaned)-len(ext)]); trimmed != "" {
			return trimmed
		}
	}
	return cleaned
}

func libraryOriginal(a assets.Asset) bool {
	return !a.ProjectID.Valid && !a.GalgameProjectID.Valid && !a.VideoProjectID.Valid && !a.MotionProjectID.Valid
}

func assetInProject(a assets.Asset, project string) bool {
	return a.ProjectID.Valid && a.ProjectID.String == project && !a.GalgameProjectID.Valid && !a.VideoProjectID.Valid && !a.MotionProjectID.Valid
}

func readAssetLink(ctx context.Context, q query, owner, project, id string) (assetLink, error) {
	var link assetLink
	err := q.QueryRowContext(ctx, `SELECT id,project_id,asset_id,folder_id,display_name,revision,CAST(created_at AS TEXT),CAST(updated_at AS TEXT) FROM asset_visual_project_links WHERE owner_user_id=? AND project_id=? AND id=?`, owner, project, id).Scan(&link.ID, &link.ProjectID, &link.AssetID, &link.Folder, &link.DisplayName, &link.Revision, &link.CreatedAt, &link.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return link, fault.New(404, "not_found", "项目素材引用不存在")
	}
	return link, err
}

func linkAsset(ctx context.Context, q query, owner, id string) (assets.Asset, error) {
	var asset assets.Asset
	err := q.QueryRowContext(ctx, `SELECT id,original_filename,display_name,media_kind,mime_type,byte_size FROM visual_assets WHERE owner_user_id=? AND id=?`, owner, id).Scan(&asset.ID, &asset.OriginalFilename, &asset.DisplayName, &asset.Kind, &asset.MIMEType, &asset.ByteSize)
	if errors.Is(err, sql.ErrNoRows) {
		return asset, fault.New(404, "not_found", "文件不存在")
	}
	return asset, err
}

func linkFile(asset assets.Asset, link assetLink) assets.File {
	project, ref := link.ProjectID, link.ID
	out := assets.File{ID: asset.ID, ProjectID: &project, OriginalFilename: asset.OriginalFilename, DisplayName: referenceName(link.DisplayName, asset.OriginalFilename), Kind: asset.Kind, MIMEType: asset.MIMEType, ByteSize: asset.ByteSize, Revision: link.Revision, CreatedAt: timestamp(link.CreatedAt), UpdatedAt: timestamp(link.UpdatedAt), Source: "library", IsReference: true, ReferenceID: &ref}
	if link.Folder.Valid {
		v := link.Folder.String
		out.FolderID = &v
	}
	return out
}

func (s ProjectAssetLinks) check(ctx context.Context, owner, project string, fresh func(context.Context) error) error {
	if s.Files == nil {
		return fault.New(503, "project_files_unavailable", "项目文件提供方尚未连接")
	}
	return s.Files.check(ctx, owner, project, fresh)
}

func (s ProjectAssetLinks) CreateReference(ctx context.Context, owner, project string, in AssetReferenceInput, fresh func(context.Context) error) (assets.File, error) {
	if err := s.check(ctx, owner, project, fresh); err != nil {
		return assets.File{}, err
	}
	if strings.TrimSpace(in.AssetID) == "" {
		return assets.File{}, fault.New(422, "validation_error", "需要有效的素材编号")
	}
	if err := projectFolder(ctx, s.DB, owner, project, in.FolderID); err != nil {
		return assets.File{}, err
	}
	asset, err := s.Files.Originals.Describe(ctx, owner, in.AssetID)
	if err != nil {
		return assets.File{}, err
	}
	if !libraryOriginal(asset) {
		return assets.File{}, fault.New(422, "scope_mismatch", "只能从文件管理导入文件")
	}
	var out assets.File
	err = sqlite.Transaction(ctx, s.DB, func(tx *sql.Tx) error {
		if err := projectWritable(ctx, tx, owner, project); err != nil {
			return err
		}
		var existing assetLink
		found := true
		err := tx.QueryRowContext(ctx, `SELECT id,project_id,asset_id,folder_id,display_name,revision,CAST(created_at AS TEXT),CAST(updated_at AS TEXT) FROM asset_visual_project_links WHERE owner_user_id=? AND project_id=? AND asset_id=?`, owner, project, asset.ID).Scan(&existing.ID, &existing.ProjectID, &existing.AssetID, &existing.Folder, &existing.DisplayName, &existing.Revision, &existing.CreatedAt, &existing.UpdatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			found = false
		} else if err != nil {
			return err
		}
		if found {
			out = linkFile(asset, existing)
			return nil
		}
		now := stamp()
		link := assetLink{ID: uuid.NewString(), ProjectID: project, AssetID: asset.ID, DisplayName: referenceName(asset.DisplayName, asset.OriginalFilename), Revision: 0, CreatedAt: now, UpdatedAt: now}
		if in.FolderID != nil {
			link.Folder = sql.NullString{String: *in.FolderID, Valid: true}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO asset_visual_project_links(id,owner_user_id,project_id,asset_id,folder_id,display_name,revision,created_at,updated_at) VALUES(?,?,?,?,?,?,0,?,?)`, link.ID, owner, link.ProjectID, link.AssetID, nullableText(link.Folder), link.DisplayName, now, now); err != nil {
			return err
		}
		out = linkFile(asset, link)
		return nil
	})
	return out, err
}

func nullableText(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	return value.String
}

func (s ProjectAssetLinks) PatchReference(ctx context.Context, owner, project, id string, in AssetReferencePatch, fresh func(context.Context) error) (assets.File, error) {
	if in.Expected < 0 {
		return assets.File{}, fault.New(422, "validation_error", "需要素材引用修订号")
	}
	if in.DisplayName == nil && in.FolderID == nil && !in.MoveToRoot {
		return assets.File{}, fault.New(422, "validation_error", "至少需要提供一个修改字段")
	}
	if in.FolderID != nil && in.MoveToRoot {
		return assets.File{}, fault.New(422, "validation_error", "folder_id 与 move_to_root 不能同时提供")
	}
	var name *string
	if in.DisplayName != nil {
		cleaned := textutil.Trim(*in.DisplayName)
		if cleaned == "" || utf8.RuneCountInString(cleaned) > 255 {
			return assets.File{}, fault.New(422, "validation_error", "名称不能为空或超过长度限制")
		}
		name = &cleaned
	}
	if err := s.check(ctx, owner, project, fresh); err != nil {
		return assets.File{}, err
	}
	if err := projectFolder(ctx, s.DB, owner, project, in.FolderID); err != nil {
		return assets.File{}, err
	}
	var out assets.File
	err := sqlite.Transaction(ctx, s.DB, func(tx *sql.Tx) error {
		if err := projectWritable(ctx, tx, owner, project); err != nil {
			return err
		}
		link, err := readAssetLink(ctx, tx, owner, project, id)
		if err != nil {
			return err
		}
		asset, err := linkAsset(ctx, tx, owner, link.AssetID)
		if err != nil {
			return err
		}
		if link.Revision != in.Expected {
			return fault.Revision(in.Expected, link.Revision, linkFile(asset, link))
		}
		display, folder := link.DisplayName, link.Folder
		if name != nil {
			display = referenceName(*name, asset.OriginalFilename)
		}
		if in.FolderID != nil || in.MoveToRoot {
			folder = sql.NullString{}
			if in.FolderID != nil {
				folder = sql.NullString{String: *in.FolderID, Valid: true}
			}
		}
		updated := stamp()
		result, err := tx.ExecContext(ctx, `UPDATE asset_visual_project_links SET folder_id=?,display_name=?,revision=?,updated_at=? WHERE owner_user_id=? AND project_id=? AND id=? AND revision=?`, nullableText(folder), display, in.Expected+1, updated, owner, project, id, in.Expected)
		if err != nil {
			return err
		}
		if changed, err := result.RowsAffected(); err != nil {
			return err
		} else if changed != 1 {
			current, loadErr := readAssetLink(ctx, tx, owner, project, id)
			if loadErr != nil {
				return loadErr
			}
			return fault.Revision(in.Expected, current.Revision, linkFile(asset, current))
		}
		link.DisplayName, link.Folder, link.Revision, link.UpdatedAt = display, folder, in.Expected+1, updated
		out = linkFile(asset, link)
		return nil
	})
	return out, err
}

func (s ProjectAssetLinks) DeleteReference(ctx context.Context, owner, project, id string, expected int64, fresh func(context.Context) error) (map[string]any, error) {
	if expected < 0 {
		return nil, fault.New(422, "validation_error", "需要素材引用修订号")
	}
	if err := s.check(ctx, owner, project, fresh); err != nil {
		return nil, err
	}
	err := sqlite.Transaction(ctx, s.DB, func(tx *sql.Tx) error {
		if err := projectWritable(ctx, tx, owner, project); err != nil {
			return err
		}
		link, err := readAssetLink(ctx, tx, owner, project, id)
		if err != nil {
			return err
		}
		if link.Revision != expected {
			asset, loadErr := linkAsset(ctx, tx, owner, link.AssetID)
			if loadErr != nil {
				return loadErr
			}
			return fault.Revision(expected, link.Revision, linkFile(asset, link))
		}
		result, err := tx.ExecContext(ctx, `DELETE FROM asset_visual_project_links WHERE owner_user_id=? AND project_id=? AND id=? AND revision=?`, owner, project, id, expected)
		if err != nil {
			return err
		}
		if changed, err := result.RowsAffected(); err != nil {
			return err
		} else if changed != 1 {
			return fault.Revision(expected, link.Revision+1, nil)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"deleted": true}, nil
}

func (s ProjectAssetLinks) ImportAssets(ctx context.Context, owner, project string, in AssetImportInput, fresh func(context.Context) error) ([]assets.File, error) {
	if in.SourceScope != "library" && in.SourceScope != "project" {
		return nil, fault.New(422, "validation_error", "素材来源范围无效")
	}
	if len(in.AssetIDs) < 1 || len(in.AssetIDs) > 100 {
		return nil, fault.New(422, "validation_error", "需要 1 到 100 个素材编号")
	}
	seen := map[string]bool{}
	for _, id := range in.AssetIDs {
		if strings.TrimSpace(id) == "" || seen[id] {
			return nil, fault.New(422, "validation_error", "素材编号不能为空或重复")
		}
		seen[id] = true
	}
	if err := s.check(ctx, owner, project, fresh); err != nil {
		return nil, err
	}
	source := ""
	if in.SourceScope == "project" {
		if in.SourceProjectID == nil || *in.SourceProjectID == "" {
			return nil, fault.New(422, "validation_error", "项目来源必须指定 source_project_id")
		}
		if *in.SourceProjectID == project {
			return nil, fault.New(422, "scope_mismatch", "不能从当前项目重复导入素材")
		}
		if err := s.check(ctx, owner, *in.SourceProjectID, fresh); err != nil {
			return nil, err
		}
		source = *in.SourceProjectID
	}
	ordered := make([]assets.Asset, 0, len(in.AssetIDs))
	for _, id := range in.AssetIDs {
		asset, err := s.Files.Originals.Describe(ctx, owner, id)
		if err != nil {
			return nil, err
		}
		if in.SourceScope == "project" {
			if !assetInProject(asset, source) {
				return nil, fault.New(422, "scope_mismatch", "素材不属于所选来源项目")
			}
		} else if !libraryOriginal(asset) {
			return nil, fault.New(422, "scope_mismatch", "素材不属于公共文件库")
		}
		ordered = append(ordered, asset)
	}
	if in.SourceScope == "project" {
		return s.copyOriginals(ctx, owner, project, ordered, fresh)
	}
	out := make([]assets.File, 0, len(ordered))
	err := sqlite.Transaction(ctx, s.DB, func(tx *sql.Tx) error {
		if err := projectWritable(ctx, tx, owner, project); err != nil {
			return err
		}
		for _, asset := range ordered {
			var link assetLink
			found := true
			err := tx.QueryRowContext(ctx, `SELECT id,project_id,asset_id,folder_id,display_name,revision,CAST(created_at AS TEXT),CAST(updated_at AS TEXT) FROM asset_visual_project_links WHERE owner_user_id=? AND project_id=? AND asset_id=?`, owner, project, asset.ID).Scan(&link.ID, &link.ProjectID, &link.AssetID, &link.Folder, &link.DisplayName, &link.Revision, &link.CreatedAt, &link.UpdatedAt)
			if errors.Is(err, sql.ErrNoRows) {
				found = false
			} else if err != nil {
				return err
			}
			if !found {
				now := stamp()
				link = assetLink{ID: uuid.NewString(), ProjectID: project, AssetID: asset.ID, DisplayName: referenceName(asset.DisplayName, asset.OriginalFilename), Revision: 0, CreatedAt: now, UpdatedAt: now}
				if _, err := tx.ExecContext(ctx, `INSERT INTO asset_visual_project_links(id,owner_user_id,project_id,asset_id,folder_id,display_name,revision,created_at,updated_at) VALUES(?,?,?,?,NULL,?,0,?,?)`, link.ID, owner, link.ProjectID, link.AssetID, link.DisplayName, now, now); err != nil {
					return err
				}
			}
			out = append(out, linkFile(asset, link))
		}
		return nil
	})
	return out, err
}

func (s ProjectAssetLinks) copyOriginals(ctx context.Context, owner, project string, ordered []assets.Asset, fresh func(context.Context) error) ([]assets.File, error) {
	if s.Files == nil || s.Files.Originals == nil {
		return nil, fault.New(503, "project_files_unavailable", "项目文件提供方尚未连接")
	}
	out := make([]assets.File, 0, len(ordered))
	for _, asset := range ordered {
		content, file, err := s.Files.Originals.Content(ctx, owner, asset.ID)
		if err != nil {
			return nil, fault.New(404, "file_missing", "来源素材文件不存在")
		}
		copied, err := s.Files.UploadProject(ctx, owner, project, assetapi.ProjectUpload{
			RequestID:   uuid.NewString(),
			Filename:    file.OriginalFilename,
			MIME:        file.MIMEType,
			DisplayName: file.DisplayName,
			Source:      content,
			ByteSize:    file.ByteSize,
			MaxBytes:    file.ByteSize,
		}, fresh)
		content.Close()
		if err != nil {
			return nil, err
		}
		out = append(out, copied)
	}
	return out, nil
}
