package project

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCreativeWriteContractsRejectSpoofedServerFieldsAndInvalidShotPlans(t *testing.T) {
	for _, raw := range []string{`{"kind":"character","title":"  "}`, `{"kind":"character","title":"A","id":"fake"}`, `{"kind":"character","title":"A","facts":"retired"}`, `{"kind":"scene","title":"A","voice_asset_id":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"}`, `{"kind":"character","title":"A","candidate_task_ids":["aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"]}`} {
		if _, err := DecodeCardData(json.RawMessage(raw)); err == nil {
			t.Fatal("unsafe card accepted", raw)
		}
	}
	if card, err := DecodeCardData(json.RawMessage(`{"kind":"character","title":"  A  "}`)); err != nil || card.Title != "A" || card.CandidateAssets == nil {
		t.Fatal(card, err)
	}
	shot := `{"id":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","title":"A"}`
	for _, raw := range []string{`{"shots":[]}`, `{"expected_revision":-1}`, `{"expected_revision":0,"shots":[` + shot + `,` + shot + `]}`, `{"expected_revision":0,"shots":[` + strings.TrimSuffix(shot, "}") + `,"duration":0}]}`, `{"expected_revision":0,"shots":[` + strings.TrimSuffix(shot, "}") + `,"source":{"scene_id":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb","revision":0,"start":5,"end":2}}]}`, `{"expected_revision":0,"shots":[` + strings.TrimSuffix(shot, "}") + `,"previs":{"scene_id":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb","stage_revision":0,"overrides":{"objects":[{"id":"x","asset":"forged"}]}}}]}`} {
		if _, err := DecodeStoryboard(json.RawMessage(raw)); err == nil {
			t.Fatal("unsafe storyboard accepted", raw)
		}
	}
	if _, err := DecodeStoryboard(json.RawMessage(`{"expected_revision":0,"shots":[` + shot + `]}`)); err != nil {
		t.Fatal(err)
	}
}
