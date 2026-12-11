package project

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/visual-workshop/internal/contracts"
)

func TestInputSnapshotNormalizationAndCaptureMatchPureSource(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-input-references.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Normalization []struct {
			Name     string          `json:"name"`
			Input    json.RawMessage `json:"input"`
			Valid    bool            `json:"valid"`
			Expected json.RawMessage `json:"expected"`
		} `json:"normalization"`
		Capture []struct {
			Name     string            `json:"name"`
			Draft    json.RawMessage   `json:"draft"`
			Edges    []entityedit.Item `json:"edges"`
			Valid    bool              `json:"valid"`
			Expected json.RawMessage   `json:"expected"`
		} `json:"capture"`
	}
	if json.Unmarshal(raw, &fixture) != nil || len(fixture.Normalization) != 16 || len(fixture.Capture) != 10 {
		t.Fatal("source snapshot oracle incomplete")
	}
	compare := func(t *testing.T, actual, want json.RawMessage, valid bool, err error) {
		t.Helper()
		if (err == nil) != valid {
			t.Fatalf("validity mismatch: %s %v", actual, err)
		}
		if err != nil {
			return
		}
		var got, expected any
		if json.Unmarshal(actual, &got) != nil || json.Unmarshal(want, &expected) != nil || !reflect.DeepEqual(got, expected) {
			t.Fatalf("snapshot mismatch\ngot %s\nwant %s", actual, want)
		}
	}
	for _, test := range fixture.Normalization {
		t.Run("normalize/"+test.Name, func(t *testing.T) {
			actual, err := NormalizeInputReferences(test.Input)
			compare(t, actual, test.Expected, test.Valid, err)
		})
	}
	for _, test := range fixture.Capture {
		t.Run("capture/"+test.Name, func(t *testing.T) {
			before, _ := json.Marshal(test.Edges)
			draft := string(test.Draft)
			actual, err := CaptureInputReferences(test.Draft, test.Edges, "target")
			compare(t, actual, test.Expected, test.Valid, err)
			after, _ := json.Marshal(test.Edges)
			if string(before) != string(after) || string(test.Draft) != draft {
				t.Fatal("capture rewrote input/edges")
			}
		})
	}
}
func TestInputReferenceFieldSourceCannotBeChangedByConsumer(t *testing.T) {
	first, err := contracts.InputReferenceFields()
	if err != nil || len(first) != 12 {
		t.Fatal(first, err)
	}
	first[0] = "forged-field"
	second, err := contracts.InputReferenceFields()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range second {
		if name == "forged-field" || name == "incoming_edges" || name == "legacy_subject" {
			t.Fatal("invalid capture field source", second)
		}
	}
}
