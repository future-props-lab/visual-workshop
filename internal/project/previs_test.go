package project

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestPrevisDocumentValidatesObjectsInArrays(t *testing.T) {
	for _, doc := range []string{
		`{"objects":[{"asset":{"url":"outside"}}]}`,
		`{"objects":[{"children":[{"asset":{"provider":"outside"}}]}]}`,
		`{"objects":[{"asset":{"kind":"model","path":"assets/project-models/old/part.glb"}}]}`,
		`{"objects":[{"asset":{"kind":"model","path":"assets/project-models/old.glb","recipe":"outside"}}]}`,
		`{"objects":[{"asset":{"kind":"image","path":"assets/project-models/old.glb"}}]}`,
	} {
		if err := ValidatePrevisDocument(json.RawMessage(doc)); err == nil {
			t.Errorf("accepted invalid scene %s", doc)
		}
	}
	doc := json.RawMessage(`{"objects":[{"asset":{"kind":"model","path":"assets/project-models/a.glb"}},{"asset":{"kind":"built-in"}},{"children":[{"asset":{"kind":"model","path":"assets/project-models/b.glb"}}]}]}`)
	if err := ValidatePrevisDocument(doc); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(SceneAssets(doc), []string{"a", "b"}) {
		t.Fatal("nested model missing", SceneAssets(doc))
	}
	changed := RemapSceneModels(doc, map[string]string{"a": "new-a", "b": "new-b"})
	if !slices.Equal(SceneAssets(changed), []string{"new-a", "new-b"}) {
		t.Fatal("nested model not remapped", string(changed))
	}
}
