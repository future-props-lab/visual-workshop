package project

import (
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"testing"
)

func TestLegacyOutputInputUsesSubmittedReferencesAndNeverNewerDraft(t *testing.T) {
	node := entityedit.Item{}
	json.Unmarshal([]byte(`{"id":"node","kind":"image","generation_draft":{"prompt":"a newer prompt","reference_asset_ids":["newer-asset"],"prompt_versions":[{"id":"older","name":"Original","prompt":"submitted prompt"}]}}`), &node)
	raw := RecoverOutputInput("task", "node", "image", json.RawMessage(`{"prompt":"submitted prompt","reference_asset_ids":["submitted-asset"]}`), nil, node)
	var recovered map[string]any
	if json.Unmarshal(raw, &recovered) != nil {
		t.Fatal("recovery missing")
	}
	if recovered["status"] != "recovered" || recovered["id"] != "legacy:task" || recovered["prompt_version_id"] != "older" {
		t.Fatal(recovered)
	}
	draft := recovered["draft"].(map[string]any)
	if draft["prompt"] != "submitted prompt" || draft["reference_asset_ids"].([]any)[0] != "submitted-asset" {
		t.Fatal("newer draft replaced historical input")
	}
	partial := RecoverOutputInput("task", "node", "image", json.RawMessage(`{"prompt":"submitted prompt"}`), nil, node)
	json.Unmarshal(partial, &recovered)
	if recovered["status"] != "partial" {
		t.Fatal("incomplete old input advertised as complete")
	}
	if raw := RecoverOutputInput("task", "node", "image", json.RawMessage(`{"prompt":null}`), nil, node); raw != nil {
		t.Fatal("missing prompt invented")
	}
	stored := json.RawMessage(`{"id":"stored","kind":"image","status":"partial"}`)
	if string(RecoverOutputInput("task", "node", "image", nil, stored, node)) != string(stored) {
		t.Fatal("immutable stored input rewritten")
	}
}
