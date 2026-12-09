package generationinput

import (
	_ "embed"
	"encoding/json"
	"reflect"
	"testing"
)

//go:embed testdata/python-batches.json
var batchOracle []byte

func TestBatchBoundaryMatchesActualSourceDTOAndExplicitImageConstruction(t *testing.T) {
	var fixture struct {
		Python, Pydantic string
		SourceSHA        string `json:"source_sha256"`
		Cases            []struct {
			Name, Raw  string
			Valid      bool
			Arguments  json.RawMessage
			Fields     []string
			GridSize   int    `json:"grid_size"`
			GridOutput string `json:"grid_output"`
		}
	}
	if err := json.Unmarshal(batchOracle, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.Python != "3.13.15" || fixture.Pydantic != "2.14.4" || len(fixture.SourceSHA) != 64 || len(fixture.Cases) != 30 {
		t.Fatal("incomplete Source batch oracle")
	}
	for _, c := range fixture.Cases {
		t.Run(c.Name, func(t *testing.T) {
			raw, count, output, err := NormalizeBatch(json.RawMessage(c.Raw))
			if (err == nil) != c.Valid {
				t.Fatal("Source acceptance differs", err)
			}
			if err != nil {
				return
			}
			request, err := Normalize(raw)
			if err != nil {
				t.Fatal(err)
			}
			if !jsonSame(request.Arguments, c.Arguments) || !reflect.DeepEqual(request.ExplicitFields, c.Fields) || count != c.GridSize || output != c.GridOutput {
				t.Fatal("Source batch conversion differs", string(request.Arguments), request.ExplicitFields, count, output)
			}
		})
	}
}

func TestBatchPreservesExcludedCanvasMaterials(t *testing.T) {
	for _, v := range readOracle(t).Resolution {
		if v.Name != "image merges old and singular" {
			continue
		}
		for _, grid := range []int{1, 4, 9} {
			input := map[string]any{"model_id": "model", "prompt": "example", "canvas_node_id": "target", "expected_canvas_revision": 2, "reference_asset_ids": []string{}, "omitted_asset_ids": []string{"asset"}}
			if grid == 1 {
				input["kind"] = "image"
				input["omitted_asset_ids"] = []string{"asset"}
			} else {
				input["grid_size"] = grid
				input["grid_output"] = "nodes"
			}
			raw, _ := json.Marshal(input)
			if grid != 1 {
				var err error
				raw, _, _, err = NormalizeBatch(raw)
				if err != nil {
					t.Fatal(err)
				}
			}
			req, err := Normalize(raw)
			if err != nil {
				t.Fatal(err)
			}
			res, err := Resolve(req, v.Facts, v.Rules)
			if err != nil {
				t.Fatal(err)
			}
			fields, _ := decode(res.Request.Arguments)
			if ids, ok := fields["reference_asset_ids"].([]any); ok && len(ids) != 0 {
				t.Fatalf("grid=%d included omitted references: %v", grid, ids)
			}
		}
		return
	}
	t.Fatal("missing fixture")
}
