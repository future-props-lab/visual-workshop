package project

import (
	"encoding/json"
	"testing"
)

func TestLibraryCardInputBoundaries(t *testing.T) {
	const base = `{"kind":"character","title":"分支","parent_id":"e388dafa-a6b4-4a55-9144-fda6d1bb064c","parent_asset_id":"6c5e61cc-0905-4d09-92cb-a2cb3cec8ac2"`
	for _, tc := range []struct {
		suffix  string
		inherit bool
	}{{"}", true}, {`,"voice_asset_id":null}`, false}} {
		in, err := DecodeLibraryCard(json.RawMessage(base + tc.suffix))
		if err != nil || in.InheritVoice != tc.inherit {
			t.Fatal(in, err)
		}
	}
	const tasks = `,"candidate_task_ids":["4f53208a-5f54-4967-9102-46f53761344c"]`
	if _, err := DecodeLibraryCard(json.RawMessage(base + tasks + "}")); err == nil {
		t.Fatal("created with unverified tasks")
	}
	raw := json.RawMessage(base + tasks + `,"expected_revision":0,"sync_confirmation":"token"}`)
	in, err := DecodeLibraryCardUpdate(raw)
	if err != nil || in.Confirmation == nil || *in.Confirmation != "token" || len(in.Data.CandidateTasks) != 1 {
		t.Fatal(in, err)
	}
	if _, err := DecodeCardImageUpdate(raw); err == nil {
		t.Fatal("project editor accepted library sync")
	}
	for _, suffix := range []string{`,"expected_revision":null}`, `,"expected_revision":0,"sync_confirmation":true}`, `,"expected_revision":0,"source_project_id":null}`} {
		if _, err := DecodeLibraryCardUpdate(json.RawMessage(base + suffix)); err == nil {
			t.Fatal("accepted", suffix)
		}
	}
}
