package project

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestImmutableInputAssetsMatchOriginalPythonAndIgnoreNewerDraft(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-canvas-assets.json")
	if err != nil {
		t.Fatal(err)
	}
	var oracle struct {
		Revisions []struct {
			Name   string          `json:"name"`
			Input  json.RawMessage `json:"input"`
			Assets []string        `json:"assets"`
		} `json:"revisions"`
	}
	if json.Unmarshal(raw, &oracle) != nil || len(oracle.Revisions) != 12 {
		t.Fatal("immutable input oracle incomplete")
	}
	for _, test := range oracle.Revisions {
		t.Run(test.Name, func(t *testing.T) {
			assets, err := InputRevisionAssets(test.Input)
			if err != nil || !reflect.DeepEqual(assets, test.Assets) {
				t.Fatal(assets, test.Assets, err)
			}
		})
	}
}
func TestDispatchedPayloadAndHistoricalItemsHaveSeparateAssetSources(t *testing.T) {
	ids, err := RequestCanvasAssets(json.RawMessage(`{"reference_asset_id":"first","reference_asset_ids":["","second"],"audio_asset_ids":["third"],"prompt_versions":[{"references":{"video_asset_ids":["not-the-dispatched-input"]}}]}`))
	if err != nil || !reflect.DeepEqual(ids, []string{"first", "second", "third"}) {
		t.Fatal(ids, err)
	}
	ids, err = SnapshotCanvasAssets(json.RawMessage(`[{"asset_id":"saved"},{"text":"plain"},{"asset_id":null}]`))
	if err != nil || !reflect.DeepEqual(ids, []string{"saved"}) {
		t.Fatal(ids, err)
	}
	for _, raw := range []json.RawMessage{json.RawMessage(`{"references":{"design_references":[null]}}`), json.RawMessage(`{"resolved_inputs":[{"asset_id":10}]}`), json.RawMessage(`{"references":"invalid"}`)} {
		if _, err = InputRevisionAssets(raw); err == nil {
			t.Fatal("bad immutable snapshot silently dropped", string(raw))
		}
	}
}
