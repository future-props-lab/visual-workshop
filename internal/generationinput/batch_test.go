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
