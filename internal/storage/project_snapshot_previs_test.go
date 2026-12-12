package storage

import (
	"encoding/json"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/future-props-lab/visual-workshop/internal/contracts"
)

func TestProjectSnapshotPrevisRoundTrip(t *testing.T) {
	snapshots, projects, files, source, _ := snapshotFixture(t)
	ctx := t.Context()
	scenes := PrevisScenes{Projects: projects, Assets: files.Originals}
	version := 1
	doc := json.RawMessage(`{"version":1,"objects":[],"gridVisible":true,"view":{"position":{},"target":{}}}`)
	created, err := scenes.Create(ctx, "owner", source, PrevisSceneInput{Title: "Scene", FormatVersion: &version, Document: doc})
	if err != nil {
		t.Fatal(err)
	}

	file, _, err := snapshots.Export(ctx, "owner", source, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	imported, warnings, err := snapshots.Import(ctx, "owner", file, projectFresh)
	if err != nil {
		t.Fatal(err)
	}
	if imported.ID == source || len(warnings) != 0 {
		t.Fatal("unexpected import", imported.ID, warnings)
	}
	rows, ids, err := snapshots.snapshotScenes(ctx, imported.ID)
	if err != nil || len(rows) != 1 || len(ids) != 1 {
		t.Fatal("missing imported scene", err)
	}
	restored, err := projects.PrevisScene(ctx, "owner", imported.ID, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	type scene struct {
		ID, Title string
		Version   int `json:"format_version"`
		Document  map[string]any
	}
	var before, after scene
	if err = json.Unmarshal(created, &before); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(restored, &after); err != nil {
		t.Fatal(err)
	}
	if after.ID == "" || after.ID == before.ID || after.Title != "Scene" || after.Version != 1 || !reflect.DeepEqual(after.Document, before.Document) {
		t.Fatal("scene identity or content did not round-trip", before, after)
	}
}

func TestProjectSnapshotPrevisCreateContract(t *testing.T) {
	const shotID = "8de386cc-0df0-4b19-bc2e-557c554082d6"
	scene := map[string]any{
		"format_version": 1, "title": "Scene", "document": map[string]any{},
		"script_source": map[string]any{"scene_id": shotID, "revision": 0},
	}
	if _, err := contracts.Read("PrevisSceneCreate", scene); err != nil {
		t.Fatal(err)
	}
	for key, invalid := range map[string]any{
		"format_version": 2,
		"title":          strings.Repeat("景", 121),
		"document":       []any{},
		"script_source":  map[string]any{"scene_id": shotID, "revision": -1},
		"revision":       0,
	} {
		t.Run(key, func(t *testing.T) {
			candidate := maps.Clone(scene)
			candidate[key] = invalid
			if _, err := contracts.Read("PrevisSceneCreate", candidate); err == nil {
				t.Errorf("invalid scene field accepted: %s", key)
			}
		})
	}
}
