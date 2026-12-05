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
