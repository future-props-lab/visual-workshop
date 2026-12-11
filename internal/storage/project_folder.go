package storage

import (
	"context"
	"path/filepath"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/google/uuid"
)

type ProjectFolders struct {
	Projects *Projects
	Root     string
}

// VisualProjectFolder resolves the authenticated owner's project directory.
// No caller-supplied path reaches the native opener.
func (s ProjectFolders) VisualProjectFolder(ctx context.Context, owner, project string) (string, error) {
	if _, err := uuid.Parse(project); err != nil {
		return "", fault.New(422, "validation_error", "项目编号无效")
	}
	if _, err := s.Projects.Get(ctx, owner, project); err != nil {
		return "", err
	}
	folder, err := privatefile.CheckRoot(filepath.Join(s.Root, "assets", "accounts", owner, "applications", "visual-workshop", "projects", project))
	if err != nil {
		return "", fault.New(409, "project_folder_missing", "项目文件夹不存在")
	}
	return folder, nil
}
