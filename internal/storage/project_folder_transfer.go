package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/google/uuid"
)

type projectFolderRecord struct {
	ID     string  `json:"id"`
	Parent *string `json:"parent_id"`
	Name   string  `json:"name"`
}

func (s *ProjectFiles) projectFolders(ctx context.Context, owner, projectID string) ([]projectFolderRecord, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,parent_id,name FROM visual_asset_folders WHERE owner_user_id=? AND project_id=? ORDER BY created_at,id`, owner, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []projectFolderRecord{}
	for rows.Next() {
		var item projectFolderRecord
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

// Parent-first traversal visits every folder once, including a list stored in reverse order.
func orderedFolders(items []projectFolderRecord) ([]projectFolderRecord, error) {
	byID := make(map[string]bool, len(items))
	byParent := make(map[string][]projectFolderRecord)
	order := make([]projectFolderRecord, 0, len(items))
	for _, item := range items {
		name := strings.TrimSpace(item.Name)
		if item.ID == "" || byID[item.ID] || name == "" || len([]rune(name)) > 120 {
			return nil, errors.New("视觉项目文件夹结构无效")
		}
		byID[item.ID] = true
		if item.Parent == nil {
			order = append(order, item)
		} else {
			byParent[*item.Parent] = append(byParent[*item.Parent], item)
		}
	}
	for parent := range byParent {
		if !byID[parent] {
			return nil, errors.New("视觉项目文件夹父级不存在")
		}
	}
	for i := 0; i < len(order); i++ {
		order = append(order, byParent[order[i].ID]...)
	}
	if len(order) != len(items) {
		return nil, errors.New("视觉项目文件夹不能形成循环")
	}
	return order, nil
}

// The caller supplies its existing request namespace so a retry resolves to
// the same folder IDs. Reuse requires the entire target row to match.
func (s *ProjectFiles) restoreProjectFolders(ctx context.Context, owner, projectID, namespace string, folders []projectFolderRecord) (map[string]string, error) {
	mapping := make(map[string]string, len(folders))
	if len(folders) == 0 {
		return mapping, nil
	}
	err := sqlite.Transaction(ctx, s.DB, func(tx *sql.Tx) error {
		now := stamp()
		for _, folder := range folders {
			next := uuid.NewSHA1(uuid.NameSpaceURL, []byte(namespace+"\x00"+folder.ID)).String()
			var parent any
			if folder.Parent != nil {
				id, ok := mapping[*folder.Parent]
				if !ok {
					return fault.New(409, "project_folder_conflict", "无法确认素材文件夹的上级")
				}
				parent = id
			}
			result, err := tx.ExecContext(ctx, `INSERT INTO visual_asset_folders(id,owner_user_id,project_id,parent_id,name,revision,created_at,updated_at) VALUES(?,?,?,?,?,0,?,?) ON CONFLICT(id) DO NOTHING`, next, owner, projectID, parent, folder.Name, now, now)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if n == 0 {
				var matched bool
				if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM visual_asset_folders WHERE id=? AND owner_user_id=? AND project_id=? AND parent_id IS ? AND name=?)`, next, owner, projectID, parent, folder.Name).Scan(&matched); err != nil {
					return err
				}
				if !matched {
					return fault.New(409, "project_folder_conflict", "无法确认副本中的素材文件夹")
				}
			}
			mapping[folder.ID] = next
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return mapping, nil
}
