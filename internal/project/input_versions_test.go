package project

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestInputVersionMergeAndRestoreMatchOriginalPureCanvasOwner(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-input-versions.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name    string          `json:"name"`
			Input   json.RawMessage `json:"input"`
			Current struct {
				Nodes json.RawMessage `json:"nodes"`
				Edges json.RawMessage `json:"edges"`
			} `json:"current"`
			Valid    bool            `json:"valid"`
			Expected json.RawMessage `json:"expected"`
		} `json:"cases"`
	}
	if json.Unmarshal(raw, &fixture) != nil || len(fixture.Cases) != 25 {
		t.Fatal("input version oracle incomplete")
	}
	for _, test := range fixture.Cases {
		t.Run(test.Name, func(t *testing.T) {
			beforeInput, beforeNodes, beforeEdges := string(test.Input), string(test.Current.Nodes), string(test.Current.Edges)
			normalized, err := NormalizeInputVersions(test.Input, Canvas{Nodes: test.Current.Nodes, Edges: test.Current.Edges})
			if (err == nil) != test.Valid {
				t.Fatalf("input version validity mismatch: %v", err)
			}
			if string(test.Input) != beforeInput || string(test.Current.Nodes) != beforeNodes || string(test.Current.Edges) != beforeEdges {
				t.Fatal("normalization changed stored/caller bytes")
			}
			if err != nil {
				return
			}
			result, err := json.Marshal(normalized)
			if err != nil {
				t.Fatal(err)
			}
			var got, want any
			if json.Unmarshal(result, &got) != nil || json.Unmarshal(test.Expected, &want) != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("input version mismatch\ngot %s\nwant %s", result, test.Expected)
			}
			// Structural migration alone must not open the public writer prematurely.
			var source struct {
				Nodes []struct {
					Kind string `json:"kind"`
				} `json:"nodes"`
			}
			json.Unmarshal(test.Input, &source)
			for _, node := range source.Nodes {
				if node.Kind != "text" {
					if _, err := DecodeCanvas(test.Input); err == nil {
						t.Fatal("public media gate was removed")
					}
					break
				}
			}
		})
	}
}

func TestInputVersionWireKeepsOriginalDeclaredFloatKinds(t *testing.T) {
	raw := json.RawMessage(`{"expected_revision":0,"nodes":[{"id":"audio","title":"Audio","kind":"audio","position":{"x":0,"y":1},"generation_draft":{"prompt_influence":1}}]}`)
	normalized, err := NormalizeInputVersions(raw, Canvas{Nodes: json.RawMessage(`[]`), Edges: json.RawMessage(`[]`)})
	if err != nil {
		t.Fatal(err)
	}
	var position, draft map[string]json.RawMessage
	json.Unmarshal(normalized.Nodes[0]["position"], &position)
	json.Unmarshal(normalized.Nodes[0]["generation_draft"], &draft)
	if string(position["x"]) != "0.0" || string(position["y"]) != "1.0" || string(draft["prompt_influence"]) != "1.0" {
		t.Fatal("typed wire values would change original fingerprint", position, draft)
	}
}
