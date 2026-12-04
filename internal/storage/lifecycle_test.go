package storage

import (
	"context"
	"github.com/future-props-lab/visual-workshop/internal/schema"
	"os"
	"path/filepath"
	"testing"
)

type stopReferences struct{ calls int }

func (s *stopReferences) ResumePending(context.Context) error { s.calls++; return nil }
func TestStopChecksMatchTheCurrentOwnedSchemas(t *testing.T) {
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.Chmod(root, 0700)
	if err = schema.Initialize(ctx, root); err != nil {
		t.Fatal(err)
	}
	db, err := schema.Open(ctx, root, "visual")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	files, err := schema.Open(ctx, root, "assets")
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	render, err := schema.Open(ctx, root, "rendering")
	if err != nil {
		t.Fatal(err)
	}
	defer render.Close()
	refs := &stopReferences{}
	checks := StopChecks{Business: db, Files: files, Rendering: render, References: refs}
	blockers, err := checks.Blockers(ctx)
	if err != nil || len(blockers) != 0 || refs.calls != 1 {
		t.Fatal(blockers, err)
	}
	checks.Files = nil
	if _, err = checks.Blockers(ctx); err == nil {
		t.Fatal("missing required owner store treated as empty")
	}
}
