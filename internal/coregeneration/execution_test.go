package coregeneration

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
)

func TestCoreExecutionMatchesActualSourcePreparationLoop(t *testing.T) {
	raw, err := os.ReadFile("source-executions.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name           string
			Arguments      json.RawMessage
			Fields         []string
			WorkflowFields []string `json:"workflow_fields"`
			References     map[string]string
			Expected       json.RawMessage
		}
	}
	if err = json.Unmarshal(raw, &fixture); err != nil || len(fixture.Cases) != 215 {
		t.Fatal("missing Source loop vectors", err)
	}
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			request := generationinput.Request{Arguments: tc.Arguments, ExplicitFields: tc.Fields, WorkflowFields: tc.WorkflowFields}
			args, err := decode(tc.Arguments)
			if err != nil {
				t.Fatal(err)
			}
			refs := map[string]protocol.Resource{}
			for id, mapped := range tc.References {
				refs[id] = protocol.Resource{ID: mapped, ApplicationID: ApplicationID}
			}
			before, _ := json.Marshal([]any{request, refs})
			result, err := PrepareExecution("project-fixture", "00112233-4455-4677-8899-aabbccddeeff", protocol.GenerationModel{ModelID: text(args["model_id"]), ProviderID: "provider-fixture", ProviderKind: "provider-fixture", ModelSlug: "slug-fixture"}, request, refs)
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			actual, err := decode(data)
			if err != nil {
				t.Fatal(err)
			}
			expected, err := decode(tc.Expected)
			if err != nil {
				t.Fatal(err)
			}
			delete(actual, "messages")
			delete(actual, "tools")
			if !reflect.DeepEqual(actual, expected) {
				t.Fatalf("Core execution differs\ngot %s\nwant %s", data, tc.Expected)
			}
			after, _ := json.Marshal([]any{request, refs})
			if !bytes.Equal(before, after) {
				t.Fatal("source facts mutated")
			}
		})
	}
}
func TestCoreExecutionRejectsMissingForeignAndAdditionalOriginals(t *testing.T) {
	request, err := generationinput.Normalize(json.RawMessage(`{"kind":"image","model_id":"model","prompt":"subject","reference_asset_ids":["one"]}`))
	if err != nil {
		t.Fatal(err)
	}
	selection := protocol.GenerationModel{ModelID: "model", ProviderID: "provider", ProviderKind: "native", ModelSlug: "slug"}
	for _, refs := range []map[string]protocol.Resource{nil, {"one": {ID: "resource", ApplicationID: "other-app"}}, {"one": {ID: "resource", ApplicationID: ApplicationID}, "extra": {ID: "extra", ApplicationID: ApplicationID}}} {
		if _, err := PrepareExecution("project", "00112233-4455-4677-8899-aabbccddeeff", selection, request, refs); err == nil {
			t.Fatal("unverified originals accepted")
		}
	}
}
