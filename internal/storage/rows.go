package storage

import (
	"context"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

func (s *Projects) rowsJSON(ctx context.Context, statement string, jsonFields map[string]bool, args ...any) ([]map[string]any, error) {
	return sqlite.JSONRows(ctx, s.db, statement, jsonFields, args...)
}
