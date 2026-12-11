package storage

import (
	"context"
	"database/sql"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

// ProjectFiles owns this application's project facts and its Assets database.
// The Core HTTP library only dispatches an explicit project scope to this port.
type ProjectFiles struct {
	DB          *sql.DB
	Projects    *Projects
	Originals   *assets.Store
	StagingRoot string
}

func (s *ProjectFiles) check(ctx context.Context, owner, project string, fresh func(context.Context) error) error {
	if s == nil || s.DB == nil || s.Projects == nil || s.Originals == nil || fresh == nil {
		return fault.New(503, "project_files_unavailable", "项目文件提供方尚未连接")
	}
	if err := fresh(ctx); err != nil {
		return err
	}
	_, err := s.Projects.Get(ctx, owner, project)
	return err
}
func projectFileName(name, original string) string {
	name = strings.TrimSpace(name)
	ext := filepath.Ext(original)
	if len(name) > len(ext) && ext != "" && strings.HasSuffix(strings.ToLower(name), strings.ToLower(ext)) {
		name = strings.TrimSpace(name[:len(name)-len(ext)])
	}
	return name
}
func projectFolder(ctx context.Context, q query, owner, project string, id *string) error {
	if id == nil {
		return nil
	}
	var p sql.NullString
	err := q.QueryRowContext(ctx, `SELECT project_id FROM visual_asset_folders WHERE owner_user_id=? AND id=?`, owner, *id).Scan(&p)
	if err == sql.ErrNoRows {
		return fault.New(404, "not_found", "文件夹不存在")
	}
	if err != nil {
		return err
	}
	if !p.Valid || p.String != project {
		return fault.New(409, "scope_mismatch", "文件夹不属于当前项目")
	}
	return nil
}
func projectWritable(ctx context.Context, q query, owner, project string) error {
	var id string
	var deleted bool
	err := q.QueryRowContext(ctx, `SELECT id,deleted FROM asset_reference_sets WHERE owner_user_id=? AND service_id='visual' AND resource_kind='canvas' AND resource_id=?`, owner, project).Scan(&id, &deleted)
	if err == sql.ErrNoRows {
		return fault.New(503, "project_scope_unverified", "项目文件范围尚未核验")
	}
	if err != nil {
		return err
	}
	if deleted {
		return fault.New(404, "not_found", "项目已删除")
	}
	var pending bool
	err = q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM asset_reference_intents WHERE owner_user_id=? AND reference_set_id=? AND state='prepared' AND expected_resource_revision>=0)`, owner, id).Scan(&pending)
	if err != nil {
		return err
	}
	if pending {
		return fault.New(409, "visual_project_deletion_pending", "项目存在未完成的引用变更")
	}
	return nil
}
func (s *ProjectFiles) ProjectFolders(ctx context.Context, owner, project string, fresh func(context.Context) error) ([]assets.Folder, error) {
	if err := s.check(ctx, owner, project, fresh); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,parent_id,name,revision,CAST(created_at AS TEXT),CAST(updated_at AS TEXT) FROM visual_asset_folders WHERE owner_user_id=? AND project_id=? ORDER BY name COLLATE NOCASE,id`, owner, project)
	if err != nil {
		return nil, err
	}
	out := []assets.Folder{}
	for rows.Next() {
		var f assets.Folder
		var parent sql.NullString
		if err = rows.Scan(&f.ID, &parent, &f.Name, &f.Revision, &f.CreatedAt, &f.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		f.ProjectID = &project
		if parent.Valid {
			v := parent.String
			f.ParentID = &v
		}
		f.CreatedAt = timestamp(f.CreatedAt)
		f.UpdatedAt = timestamp(f.UpdatedAt)
		out = append(out, f)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	return out, s.check(ctx, owner, project, fresh)
}
func (s *ProjectFiles) ProjectFiles(ctx context.Context, owner, project string, in assets.LibraryQuery, references bool, fresh func(context.Context) error) ([]assets.File, error) {
	if err := s.check(ctx, owner, project, fresh); err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(in.Query) > 255 || (in.Sort != "" && in.Sort != "updated" && in.Sort != "name") {
		return nil, fault.New(422, "validation_error", "文件列表筛选无效")
	}
	switch in.Kind {
	case "", "image", "video", "audio", "font", "document":
	default:
		return nil, fault.New(422, "validation_error", "素材类型无效")
	}
	if err := projectFolder(ctx, s.DB, owner, project, in.FolderID); err != nil {
		return nil, err
	}
	// Linked placements use their own name/revision/folder; the underlying library
	// original remains owned by the same account and keeps its original identity.
	statement := `SELECT a.id,a.project_id,a.folder_id,a.original_filename,a.display_name,a.media_kind,a.mime_type,a.byte_size,a.revision,CAST(a.created_at AS TEXT) AS created_at,CAST(a.updated_at AS TEXT) AS updated_at,'project',0,NULL FROM visual_assets a WHERE a.owner_user_id=? AND a.project_id=? AND a.galgame_project_id IS NULL AND a.video_editor_project_id IS NULL AND a.motion_compositor_project_id IS NULL AND a.folder_id IS ?`
	args := []any{owner, project, in.FolderID}
	if references {
		statement += ` UNION ALL SELECT a.id,l.project_id,l.folder_id,a.original_filename,l.display_name,a.media_kind,a.mime_type,a.byte_size,l.revision,CAST(l.created_at AS TEXT),CAST(l.updated_at AS TEXT),'library',1,l.id FROM asset_visual_project_links l JOIN visual_assets a ON a.id=l.asset_id AND a.owner_user_id=l.owner_user_id WHERE l.owner_user_id=? AND l.project_id=? AND l.folder_id IS ? AND a.project_id IS NULL AND a.galgame_project_id IS NULL AND a.video_editor_project_id IS NULL AND a.motion_compositor_project_id IS NULL`
		args = append(args, owner, project, in.FolderID)
	}
	statement = `SELECT * FROM (` + statement + `) WHERE (? OR mime_type!='image/svg+xml') AND (?='' OR display_name LIKE ?) AND (?='' OR media_kind=?)`
	// Source ilike treats %/_ as wildcards. SQLite LIKE provides its ASCII case semantics.
	args = append(args, in.IncludeSVG, strings.TrimSpace(in.Query), "%"+strings.TrimSpace(in.Query)+"%", in.Kind, in.Kind)
	if in.Sort == "name" {
		statement += ` ORDER BY display_name COLLATE NOCASE,id`
	} else {
		statement += ` ORDER BY updated_at DESC,id`
	}
	rows, err := s.DB.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	out := []assets.File{}
	for rows.Next() {
		var f assets.File
		var p, folder, ref sql.NullString
		err = rows.Scan(&f.ID, &p, &folder, &f.OriginalFilename, &f.DisplayName, &f.Kind, &f.MIMEType, &f.ByteSize, &f.Revision, &f.CreatedAt, &f.UpdatedAt, &f.Source, &f.IsReference, &ref)
		if err != nil {
			rows.Close()
			return nil, err
		}
		if p.Valid {
			v := p.String
			f.ProjectID = &v
		}
		if folder.Valid {
			v := folder.String
			f.FolderID = &v
		}
		if ref.Valid {
			v := ref.String
			f.ReferenceID = &v
		}
		f.DisplayName = projectFileName(f.DisplayName, f.OriginalFilename)
		f.CreatedAt = timestamp(f.CreatedAt)
		f.UpdatedAt = timestamp(f.UpdatedAt)
		out = append(out, f)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if references {
		sort.SliceStable(out, func(i, j int) bool {
			if in.Sort == "name" {
				return strings.ToLower(out[i].DisplayName) < strings.ToLower(out[j].DisplayName)
			}
			return out[i].UpdatedAt > out[j].UpdatedAt
		})
	}
	return out, s.check(ctx, owner, project, fresh)
}
