package project

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestMediaDraftPureRulesMatchOriginalPython(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-media-drafts.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Sources map[string]string `json:"sources"`
		Cases   []struct {
			Kind     string          `json:"kind"`
			Name     string          `json:"name"`
			Input    json.RawMessage `json:"input"`
			Raw      string          `json:"input_raw"`
			Valid    bool            `json:"valid"`
			Expected json.RawMessage `json:"expected"`
		} `json:"cases"`
	}
	if json.Unmarshal(raw, &fixture) != nil || len(fixture.Cases) != 63 || len(fixture.Sources) != 5 {
		t.Fatal("pure media draft oracle incomplete")
	}
	for _, test := range fixture.Cases {
		t.Run(test.Kind+"/"+test.Name, func(t *testing.T) {
			input := test.Input
			if test.Raw != "" {
				input = json.RawMessage(test.Raw)
			}
			before := string(input)
			actual, err := NormalizeMediaDraft(test.Kind, input)
			if (err == nil) != test.Valid {
				t.Fatalf("validity mismatch: %s %v", actual, err)
			}
			if string(input) != before {
				t.Fatal("normalization changed caller bytes")
			}
			if err != nil {
				return
			}
			var got, want any
			if json.Unmarshal(actual, &got) != nil || json.Unmarshal(test.Expected, &want) != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("draft mismatch\ngot %s\nwant %s", actual, test.Expected)
			}
		})
	}
}

func TestModelParameterHistoryAndMaterialParticipationSurviveDraftProjection(t *testing.T) {
	raw := json.RawMessage(`{"model_id":"model","prompt":"test","mode":"reference","model_parameter_memory":{"p:model:a":{"width":1024,"duration":6},"p:model:b":{"resolution":"768p竖","workflow_mode":"高质模式"}},"model_parameters":{"resolution":"768p竖"},"omitted_asset_ids":["video"]}`)
	value, err := NormalizeMediaDraft("video", raw)
	if err != nil {
		t.Fatal(err)
	}
	var restored map[string]json.RawMessage
	json.Unmarshal(value, &restored)
	if len(restored["model_parameter_memory"]) == 0 || len(restored["model_parameters"]) == 0 || string(restored["omitted_asset_ids"]) != `["video"]` {
		t.Fatal(string(value))
	}
}
