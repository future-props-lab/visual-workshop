package project

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
)

func TestCanvasAssetFactsMatchFrozenPythonIncludingInactiveInputs(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-canvas-assets.json")
	if err != nil {
		t.Fatal(err)
	}
	var oracle struct {
		Sources map[string]string `json:"sources"`
		Cases   []struct {
			Name     string            `json:"name"`
			Nodes    []entityedit.Item `json:"nodes"`
			Expected []CanvasAsset     `json:"expected"`
			Existing []string          `json:"existing"`
		} `json:"cases"`
	}
	if err = json.Unmarshal(raw, &oracle); err != nil {
		t.Fatal(err)
	}
	if len(oracle.Cases) != 46 || len(oracle.Sources) != 3 {
		t.Fatal("reference oracle incomplete")
	}
	for _, test := range oracle.Cases {
		t.Run(test.Name, func(t *testing.T) {
			original, _ := json.Marshal(test.Nodes)
			expected, err := ExpectedCanvasAssets(test.Nodes)
			if err != nil || !reflect.DeepEqual(expected, test.Expected) {
				t.Fatalf("typed expectations\ngot %#v\nwant %#v\n%v", expected, test.Expected, err)
			}
			existing, err := ExistingCanvasAssets(test.Nodes)
			if err != nil || !reflect.DeepEqual(existing, test.Existing) {
				t.Fatalf("stored union\ngot %#v\nwant %#v\n%v", existing, test.Existing, err)
			}
			after, _ := json.Marshal(test.Nodes)
			if string(original) != string(after) {
				t.Fatal("reference extraction changed document")
			}
		})
	}
}
func TestMalformedStoredCanvasReferenceFactsFailWithoutLosingOriginal(t *testing.T) {
	for _, raw := range []string{
		`[{"kind":"image","asset_id":42}]`,
		`[{"kind":"image","generation_draft":true}]`,
		`[{"kind":"image","generation_draft":{"prompt_versions":null}}]`,
		`[{"kind":"image","generation_draft":{"prompt_versions":[null]}}]`,
		`[{"kind":"audio","generation_draft":{"reference_asset_ids":"not-an-array"}}]`,
		`[{"kind":"image","generation_draft":{"prompt_versions":[{"references":{"video_asset_ids":[10]}}]}}]`,
	} {
		var nodes []entityedit.Item
		if err := json.Unmarshal([]byte(raw), &nodes); err != nil {
			t.Fatal(err)
		}
		original, _ := json.Marshal(nodes)
		if _, err := ExistingCanvasAssets(nodes); err == nil {
			t.Fatalf("malformed stored materials were dropped: %s", raw)
		}
		if _, err := ExpectedCanvasAssets(nodes); err == nil {
			t.Fatalf("malformed input materials were accepted: %s", raw)
		}
		after, _ := json.Marshal(nodes)
		if string(original) != string(after) {
			t.Fatal("invalid source was rewritten")
		}
	}
}
