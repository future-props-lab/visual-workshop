package project

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
)

func TestFrozenUploadInputsMatchOriginalImmutableOutputContract(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-output-inputs.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name            string
			Node            entityedit.Item
			Edges, Resolved []entityedit.Item
			Valid           bool
			Expected        json.RawMessage
		}
	}
	if err = json.Unmarshal(raw, &fixture); err != nil || len(fixture.Cases) != 21 {
		t.Fatal("output input oracle missing", err)
	}
	for _, test := range fixture.Cases {
		t.Run(test.Name, func(t *testing.T) {
			before, _ := json.Marshal([]any{test.Node, test.Edges, test.Resolved})
			got, err := FreezeCanvasOutputInput(test.Node, test.Edges, test.Resolved)
			if (err == nil) != test.Valid {
				t.Fatal("output input validity differs", err)
			}
			if err != nil {
				return
			}
			var actual, expected map[string]any
			decode := json.NewDecoder(bytes.NewReader(got))
			decode.UseNumber()
			if err = decode.Decode(&actual); err != nil {
				t.Fatal(err)
			}
			decode = json.NewDecoder(bytes.NewReader(test.Expected))
			decode.UseNumber()
			if err = decode.Decode(&expected); err != nil {
				t.Fatal(err)
			}
			if actual["id"] == "" {
				t.Fatal("new input identity missing")
			}
			actual["id"] = "frozen-input"
			if !reflect.DeepEqual(actual, expected) {
				t.Fatalf("output input differs\ngot %s\nwant %s", got, test.Expected)
			}
			after, _ := json.Marshal([]any{test.Node, test.Edges, test.Resolved})
			if string(before) != string(after) {
				t.Fatal("freezing rewrote original live inputs")
			}
		})
	}
}

func TestFrozenGenerationInputsMatchSourceRequestRevision(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-generation-revisions.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name            string
			Node            entityedit.Item
			Edges, Resolved []entityedit.Item
			Arguments       json.RawMessage
			Valid           bool
			Expected        json.RawMessage
		}
	}
	if err = json.Unmarshal(raw, &fixture); err != nil || len(fixture.Cases) != 63 {
		t.Fatal("generation revision oracle", err)
	}
	for _, test := range fixture.Cases {
		t.Run(test.Name, func(t *testing.T) {
			before, _ := json.Marshal([]any{test.Node, test.Edges, test.Resolved, test.Arguments})
			got, err := FreezeGenerationInput(test.Node, test.Edges, test.Resolved, test.Arguments)
			if (err == nil) != test.Valid {
				t.Fatal("generation revision validity", err)
			}
			if err != nil {
				return
			}
			decode := func(raw []byte) map[string]any {
				d := json.NewDecoder(bytes.NewReader(raw))
				d.UseNumber()
				var out map[string]any
				if err := d.Decode(&out); err != nil {
					t.Fatal(err)
				}
				return out
			}
			actual, expected := decode(got), decode(test.Expected)
			if actual["id"] == "" {
				t.Fatal("missing revision identity")
			}
			actual["id"] = "frozen-input"
			if !reflect.DeepEqual(actual, expected) {
				t.Fatalf("submitted input differs\ngot %s\nwant %s", got, test.Expected)
			}
			after, _ := json.Marshal([]any{test.Node, test.Edges, test.Resolved, test.Arguments})
			if !bytes.Equal(before, after) {
				t.Fatal("request or current canvas mutated")
			}
		})
	}
}
