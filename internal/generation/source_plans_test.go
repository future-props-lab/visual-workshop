package generation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"os"
	"reflect"
	"testing"
)

func canonicalPlanJSON(raw []byte) string {
	var value any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&value) != nil {
		return string(raw)
	}
	out, _ := json.Marshal(value)
	return string(out)
}
func TestActualSourcePydanticPlanVectors(t *testing.T) {
	raw, err := os.ReadFile("source-plans.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Python, Pydantic string
		Sources          map[string]string `json:"source_sha256"`
		Cases            []struct {
			Input json.RawMessage `json:"input"`
			Count int             `json:"count"`
			Tasks []struct {
				Arguments json.RawMessage   `json:"arguments"`
				Fields    []string          `json:"explicit_fields"`
				Titles    map[string]string `json:"titles"`
				Inputs    json.RawMessage   `json:"inputs"`
			} `json:"tasks"`
			References []string `json:"references"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil || fixture.Python != "3.13.15" || fixture.Pydantic != "2.14.4" || len(fixture.Sources) != 3 || len(fixture.Cases) != 10 {
		t.Fatal(err)
	}
	for index, v := range fixture.Cases {
		t.Run(fmt.Sprint(index), func(t *testing.T) {
			request, err := generationinput.Normalize(v.Input)
			if err != nil {
				t.Fatal(err)
			}
			resolved, err := generationinput.Resolve(request, generationinput.Facts{ProjectID: "project"}, generationinput.DefaultRules())
			if err != nil {
				t.Fatal(err)
			}
			resolved.Titles = map[string]string{"asset-a": "A", "asset-b": "B", "foreign": "hidden"}
			var arg map[string]json.RawMessage
			json.Unmarshal(request.Arguments, &arg)
			frozen, err := project.FreezeGenerationInput(entityedit.Item{"id": json.RawMessage(`"unbound"`), "kind": arg["kind"]}, nil, nil, request.Arguments)
			if err != nil {
				t.Fatal(err)
			}
			snapshot := Snapshot{OwnerID: "owner", ProjectID: "project", Resolved: resolved, InputRevision: frozen}
			plan, err := Build("project", protocol.GenerationModel{ModelID: "model", ProviderID: "provider", ProviderKind: "provider-kind", ProviderName: "provider", ModelSlug: "slug"}, request, snapshot, v.Count)
			if err != nil {
				t.Fatal(err)
			}
			tasks, _ := plan.Tasks()
			payloads, err := plan.Payloads()
			if err != nil {
				t.Fatal(err)
			}
			if len(tasks) != len(v.Tasks) {
				t.Fatal("task count")
			}
			for i, task := range tasks {
				expected := v.Tasks[i]
				payload, err := object(payloads[task.ID])
				if err != nil {
					t.Fatal(err)
				}
				if canonicalPlanJSON(payload["input_snapshot"]) != canonicalPlanJSON(expected.Inputs) {
					t.Fatal("provenance differs from original plan")
				}
				// The current contract adds explicit participation and model parameters.
				// Keep the frozen original vectors and project their declared new defaults.
				var currentExpected map[string]json.RawMessage
				if err := json.Unmarshal(expected.Arguments, &currentExpected); err != nil {
					t.Fatal(err)
				}
				if string(currentExpected["kind"]) != `"audio"` {
					currentExpected["omitted_asset_ids"] = json.RawMessage(`[]`)
				}
				if string(currentExpected["kind"]) == `"video"` {
					currentExpected["model_parameters"] = json.RawMessage(`{}`)
				}
				expected.Arguments, _ = json.Marshal(currentExpected)
				if canonicalPlanJSON(task.Request.Arguments) != canonicalPlanJSON(expected.Arguments) {
					t.Fatalf("args Go=%s Source=%s", task.Request.Arguments, expected.Arguments)
				}
				if !reflect.DeepEqual(task.Request.ExplicitFields, expected.Fields) || !reflect.DeepEqual(task.ReferenceTitles, expected.Titles) {
					t.Fatalf("fields/titles Go=%#v/%#v Source=%#v/%#v", task.Request.ExplicitFields, task.ReferenceTitles, expected.Fields, expected.Titles)
				}
			}
			refs, _ := plan.References()
			if !reflect.DeepEqual(refs, v.References) {
				t.Fatal("references", refs, v.References)
			}
			private, _ := plan.PrivateJSON()
			original, _ := plan.Original()
			original.Arguments[0] = '!'
			original.ExplicitFields[0] = "changed"
			private[0] = '!'
			again, _ := plan.PrivateJSON()
			if !bytes.HasPrefix(again, []byte("{")) {
				t.Fatal("clone corruption")
			}
			foreign := snapshot
			foreign.OwnerID = "other"
			if plan.MatchesSnapshot(foreign) {
				t.Fatal("owner snapshot matched")
			}
			foreign = snapshot
			foreign.ProjectID = "other"
			if plan.MatchesSnapshot(foreign) {
				t.Fatal("project snapshot matched")
			}
		})
	}
}
