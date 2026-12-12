package storage

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/projectarchive"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

func TestSnapshotRejectsInvalidPrevisBeforeCreatingProject(t *testing.T) {
	for _, target := range []string{"missing", "external", "wrong-kind", "blank-title"} {
		t.Run(target, func(t *testing.T) {
			s, projects, _, source, image := snapshotFixture(t)
			ctx := t.Context()
			doc := `{"objects":[{"asset":{"kind":"model","path":"assets/project-models/` + uuid.NewString() + `.glb"}}]}`
			title := "Scene"
			switch target {
			case "external":
				doc = `{"objects":[{"asset":{"url":"outside"}}]}`
			case "wrong-kind":
				doc = `{"objects":[{"asset":{"kind":"model","path":"assets/project-models/` + image + `.glb"}}]}`
			case "blank-title":
				title, doc = "  ", "{}"
			}
			if _, err := projects.db.ExecContext(ctx, `INSERT INTO visual_previs_scenes(id,project_id,title,format_version,document,revision,created_at,updated_at) VALUES(?,?,?,1,?,0,?,?)`, uuid.NewString(), source, title, doc, stamp(), stamp()); err != nil {
				t.Fatal(err)
			}
			file, _, err := s.Export(ctx, "owner", source, projectFresh)
			if err != nil {
				t.Fatal(err)
			}
			defer projectarchive.Discard(file)
			value, _, err := s.Import(ctx, "owner", file, projectFresh)
			var problem *fault.Error
			if !errors.As(err, &problem) || problem.Code != "invalid_project_snapshot" || problem.Status != 422 || value.ID != "" {
				t.Errorf("invalid scene accepted or wrong error: %v", err)
			}
			var other int
			if err := projects.db.QueryRowContext(ctx, "SELECT count(*) FROM visual_workshop_projects WHERE owner_user_id='owner' AND id!=?", source).Scan(&other); err != nil || other != 0 {
				t.Fatal("invalid scene created project", other, err)
			}
		})
	}
}

func TestSnapshotPrevisModelFollowsImportedOriginal(t *testing.T) {
	s, projects, files, source, _ := snapshotFixture(t)
	ctx := t.Context()
	// A minimal self-contained GLB file with a padded JSON chunk.
	const raw = `{"asset":{"version":"2.0"}} `
	glb := make([]byte, 20+len(raw))
	copy(glb, "glTF")
	binary.LittleEndian.PutUint32(glb[4:], 2)
	binary.LittleEndian.PutUint32(glb[8:], uint32(len(glb)))
	binary.LittleEndian.PutUint32(glb[12:], uint32(len(raw)))
	copy(glb[16:], "JSON")
	copy(glb[20:], raw)
	input := projectInput(glb, "scene-model")
	input.Filename, input.MIME = "scene.glb", modelMIME
	model, err := files.UploadProject(ctx, "owner", source, input, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	scenes := PrevisScenes{Projects: projects, Assets: files.Originals}
	version := 1
	doc := json.RawMessage(`{"objects":[{"asset":{"kind":"model","path":"assets/project-models/` + model.ID + `.glb"}}]}`)
	if _, err := scenes.Create(ctx, "owner", source, PrevisSceneInput{Title: "Model", FormatVersion: &version, Document: doc}); err != nil {
		t.Fatal(err)
	}
	file, _, err := s.Export(ctx, "owner", source, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	defer projectarchive.Discard(file)
	imported, _, err := s.Import(ctx, "owner", file, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	rows, _, err := s.snapshotScenes(ctx, imported.ID)
	if err != nil || len(rows) != 1 {
		t.Fatal("missing scene", err)
	}
	ids := project.SceneAssets(rows[0]["document"].(json.RawMessage))
	if len(ids) != 1 || ids[0] == model.ID {
		t.Fatal("expected a new model", ids)
	}
	asset, err := files.Originals.Describe(ctx, "owner", ids[0])
	if err != nil || asset.ProjectID.String != imported.ID || asset.MIMEType != modelMIME {
		t.Fatal("scene points outside imported project", err)
	}
}
