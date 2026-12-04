package project

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestTextCanvasProviderContractOracles(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-text-canvas.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name     string
		Input    json.RawMessage
		Valid    bool
		Expected json.RawMessage
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			input, err := DecodeCanvas(c.Input)
			if !c.Valid {
				if err == nil {
					t.Fatal("invalid source request accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			actual, _ := json.Marshal(input)
			var a, b any
			_ = json.Unmarshal(actual, &a)
			_ = json.Unmarshal(c.Expected, &b)
			if !reflect.DeepEqual(a, b) {
				t.Fatalf("provider contract differs\nactual: %s\nexpected: %s", actual, c.Expected)
			}
		})
	}
}

func TestCanvasTextChangeClearsApprovalAndCannotForgeOutputSelection(t *testing.T) {
	current := Canvas{Nodes: json.RawMessage(`[{"id":"a","title":"A","kind":"text","text":"old","approved":true,"output_sequence":5,"final_output_id":"saved-output","final_version":4}]`), Edges: json.RawMessage(`[]`), Categories: DefaultCategories(), Groups: json.RawMessage(`[]`), Cards: []string{}}
	input, err := DecodeCanvas(json.RawMessage(`{"expected_revision":0,"nodes":[{"id":"a","kind":"text","title":"A","text":"changed","approved":true,"position":{"x":1,"y":2},"output_sequence":99,"final_output_id":"forged","final_version":99}]}`))
	if err != nil {
		t.Fatal(err)
	}
	out, err := input.Replacement(current)
	if err != nil {
		t.Fatal(err)
	}
	var nodes []map[string]any
	_ = json.Unmarshal(out.Nodes, &nodes)
	if nodes[0]["approved"] != false || nodes[0]["output_sequence"] != float64(5) || nodes[0]["final_output_id"] != "saved-output" || nodes[0]["final_version"] != float64(4) {
		t.Fatal("server output/approval overwritten")
	}
}
