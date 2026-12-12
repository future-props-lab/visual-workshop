package storage

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

func TestSnapshotInvalidInventoryDoesNotCreateProject(t *testing.T) {
	s, projects, _, projectID, image := snapshotFixture(t)
	ctx := t.Context()
	file, _, err := s.Export(ctx, "owner", projectID, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	defer projectarchive.Discard(file)
	archive, _, err := projectarchive.OpenFile(ctx, file, "visual-workshop")
	if err != nil {
		t.Fatal(err)
	}
	staged, err := archive.StageAsset(ctx, s.Temporary, image)
	if err != nil {
		t.Fatal(err)
	}
	defer projectarchive.Discard(staged)
	source := projectarchive.Source{ID: image, Bytes: archive.Manifest.Assets[0].Bytes, Open: func(context.Context) (*os.File, error) { return os.Open(staged.Name()) }}
	count := func() int {
		var n int
		if err := projects.db.QueryRowContext(ctx, "SELECT count(*) FROM visual_workshop_projects").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, kind := range []string{"duplicate", "wrong-kind", "missing-folder"} {
		t.Run(kind, func(t *testing.T) {
			var payload snapshotImportPayload
			if err := json.Unmarshal(archive.Project, &payload); err != nil {
				t.Fatal(err)
			}
			sources := []projectarchive.Source{source}
			switch kind {
			case "duplicate":
				extra := source
				extra.ID = "unreferenced"
				sources = append(sources, extra)
				payload.Assets = append(payload.Assets, payload.Assets[0])
			case "wrong-kind":
				payload.Assets[0].Kind = "image|video"
			case "missing-folder":
				folder := "missing"
				payload.Assets[0].FolderID = &folder
			}
			raw, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			input, err := os.CreateTemp(s.Temporary, "invalid-")
			if err != nil {
				t.Fatal(err)
			}
			defer projectarchive.Discard(input)
			if _, err = projectarchive.Export(ctx, input, "visual-workshop", archive.Manifest.Source, raw, sources, projectarchive.DefaultLimits()); err != nil {
				t.Fatal(err)
			}
			before := count()
			value, _, err := s.Import(ctx, "owner", input, projectFresh)
			var problem *fault.Error
			if !errors.As(err, &problem) || problem.Code != "invalid_project_snapshot" || problem.Status != 422 || value.ID != "" || count() != before {
				t.Fatalf("bad inventory reached storage: %d -> %d projects, err=%v", before, count(), err)
			}
		})
	}
}

func TestSnapshotRequiresEveryInitialProjectRow(t *testing.T) {
	for _, table := range []string{"visual_workshop_projects", "visual_canvas_documents"} {
		t.Run(table, func(t *testing.T) {
			_, projects, _, _, _ := snapshotFixture(t)
			ctx := t.Context()
			if _, err := projects.db.ExecContext(ctx, "CREATE TRIGGER ignore_one BEFORE INSERT ON "+table+" BEGIN SELECT RAISE(IGNORE); END"); err != nil {
				t.Fatal(err)
			}
			err := projects.ensureReplica(ctx, "owner", "new-project", "导入", "canvas", "draft", projectFresh)
			if err == nil {
				t.Fatal("ignored write reported success")
			}
			var count int
			if err := projects.db.QueryRowContext(ctx, "SELECT count(*) FROM visual_workshop_projects WHERE id='new-project'").Scan(&count); err != nil || count != 0 {
				t.Fatal(err, count)
			}
		})
	}
}

func TestSnapshotReplayRechecksSessionAfterArchiveRead(t *testing.T) {
	s, _, _, projectID, _ := snapshotFixture(t)
	ctx := t.Context()
	file, _, err := s.Export(ctx, "owner", projectID, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	defer projectarchive.Discard(file)
	first, _, err := s.Import(ctx, "owner", file, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	denied := errors.New("revoked")
	calls := 0
	again, warnings, err := s.Import(ctx, "owner", file, func(context.Context) error {
		calls++
		if calls > 1 {
			return denied
		}
		return nil
	})
	if !errors.Is(err, denied) || again.ID != "" || len(warnings) != 0 {
		t.Fatal("replayed a project after revocation", err)
	}
	verified, _, err := s.Import(ctx, "owner", file, projectFresh)
	if err != nil || verified.ID != first.ID {
		t.Fatal("different receipt", err)
	}
}

func TestSnapshotCorruptMemberRejectedBeforeProjectCreation(t *testing.T) {
	s, projects, _, source, _ := snapshotFixture(t)
	ctx := t.Context()
	file, _, err := s.Export(ctx, "owner", source, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	defer projectarchive.Discard(file)
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(file, info.Size())
	if err != nil {
		t.Fatal(err)
	}
	damaged := false
	for _, member := range reader.File {
		if !strings.HasPrefix(member.Name, "assets/") {
			continue
		}
		offset, err := member.DataOffset()
		if err != nil {
			t.Fatal(err)
		}
		var b [1]byte
		if _, err = file.ReadAt(b[:], offset); err != nil {
			t.Fatal(err)
		}
		b[0] ^= 1
		if _, err = file.WriteAt(b[:], offset); err != nil {
			t.Fatal(err)
		}
		damaged = true
		break
	}
	if !damaged {
		t.Fatal("missing fixture original")
	}
	if value, _, err := s.Import(ctx, "owner", file, projectFresh); err == nil || value.ID != "" {
		t.Fatal("damaged original accepted", err)
	}
	var count int
	if err = projects.db.QueryRowContext(ctx, `SELECT count(*) FROM visual_workshop_projects WHERE id<>?`, source).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial project visible", count, err)
	}
}
