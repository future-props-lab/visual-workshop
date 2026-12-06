package project

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCardDeletionInputsKeepExplicitChoicesAndRejectUnconfirmedBodies(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	for _, raw := range []string{`{}`, `{"card_ids":[]}`, `{"card_ids":["bad"]}`, `{"card_ids":["` + id + `","` + id + `"]}`, `{"card_ids":["` + id + `"],"force_unlink":null}`, `{"card_ids":["` + id + `"],"owner":"foreign"}`} {
		if _, e := DecodeCardSelection(json.RawMessage(raw)); e == nil {
			t.Fatal(raw)
		}
	}
	raw := `{"card_ids":["` + id + `"],"preview_card_ids":["` + id + `"],"request_id":"` + id + `","confirmation":"` + strings.Repeat("a", 64) + `"}`
	in, e := DecodeCardDeletion(json.RawMessage(raw))
	if e != nil || in.DeleteFiles || in.Force || in.Replacements == nil || in.FileRevisions == nil {
		t.Fatal(in, e)
	}
	for _, extra := range []string{`,"file_revisions":{"` + id + `":-1}`, `,"file_revisions":{"` + id + `":1.0}`, `,"delete_files":null`, `,"force_unlink":"true"`, `,"unknown":true`} {
		if _, e := DecodeCardDeletion(json.RawMessage(strings.TrimSuffix(raw, "}") + extra + "}")); e == nil {
			t.Fatal(extra)
		}
	}
}
