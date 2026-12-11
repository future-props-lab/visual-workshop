package generationinput

import (
	"encoding/json"
	"errors"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"os"
	"reflect"
	"testing"
)

type oracle struct {
	Python, Pydantic string
	PydanticCore     string `json:"pydantic_core"`
	Sources          map[string]string
	Normalization    []struct {
		Name, Raw      string
		Valid          bool
		Expected       json.RawMessage
		Fields         []string
		WorkflowFields []string `json:"workflow_fields"`
	}
	Resolution []struct {
		Name           string
		Body           json.RawMessage
		Facts          Facts
		Rules          ReferenceRules
		Valid          bool
		Expected       json.RawMessage
		Fields         []string
		WorkflowFields []string `json:"workflow_fields"`
		Titles         map[string]string
		Inputs         []Input
		Code           string
		Status         int
	}
}

func readOracle(t *testing.T) oracle {
	t.Helper()
	raw, err := os.ReadFile("testdata/python-generation-inputs.json")
	if err != nil {
		t.Fatal(err)
	}
	var v oracle
	if err = json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if v.Python != "3.13.15" || v.Pydantic != "2.14.4" || v.PydanticCore != "2.50.5" || len(v.Normalization) < 800 || len(v.Resolution) < 35 || len(v.Sources) != 4 {
		t.Fatal("incomplete Source oracle")
	}
	return v
}
func jsonSame(a, b []byte) bool {
	left, e1 := decode(a)
	right, e2 := decode(b)
	return e1 == nil && e2 == nil && reflect.DeepEqual(left, right)
}
func TestPinnedSourceAllGenerationDTOFieldsAndTypedBoundaries(t *testing.T) {
	for _, v := range readOracle(t).Normalization {
		t.Run(v.Name, func(t *testing.T) {
			request, err := Normalize(json.RawMessage(v.Raw))
			if !v.Valid {
				if err == nil {
					t.Fatalf("accepted invalid Source input: %s", request.Arguments)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !jsonSame(request.Arguments, v.Expected) || !reflect.DeepEqual(request.ExplicitFields, v.Fields) || !reflect.DeepEqual(request.WorkflowFields, v.WorkflowFields) {
				t.Fatalf("got %s fields=%v workflow=%v\nwant %s fields=%v workflow=%v", request.Arguments, request.ExplicitFields, request.WorkflowFields, v.Expected, v.Fields, v.WorkflowFields)
			}
		})
	}
}
func TestPinnedSourceActualCanvasReferenceResolution(t *testing.T) {
	for _, v := range readOracle(t).Resolution {
		t.Run(v.Name, func(t *testing.T) {
			request, err := Normalize(v.Body)
			if err != nil {
				t.Fatal(err)
			}
			result, err := Resolve(request, v.Facts, v.Rules)
			if !v.Valid {
				var f *fault.Error
				if !errors.As(err, &f) || f.Code != v.Code || f.Status != v.Status {
					t.Fatalf("got %v want %s/%d", err, v.Code, v.Status)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !jsonSame(result.Request.Arguments, v.Expected) || !reflect.DeepEqual(result.Request.ExplicitFields, v.Fields) || !reflect.DeepEqual(result.Request.WorkflowFields, v.WorkflowFields) || !reflect.DeepEqual(result.Titles, v.Titles) || !reflect.DeepEqual(result.Inputs, v.Inputs) {
				t.Fatalf("got %+v args=%s\nwant %s fields=%v workflow=%v titles=%v inputs=%+v", result, result.Request.Arguments, v.Expected, v.Fields, v.WorkflowFields, v.Titles, v.Inputs)
			}
		})
	}
}
func TestResolutionRequiresScopedDesignEvidenceAndNeverMutatesFacts(t *testing.T) {
	v := readOracle(t).Resolution[0]
	request, err := Normalize(v.Body)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(v.Facts)
	original := append([]byte{}, request.Arguments...)
	facts := v.Facts
	facts.Design = DesignFacts{}
	if _, err = Resolve(request, facts, v.Rules); err == nil {
		t.Fatal("zero design facts authorized target")
	}
	facts = v.Facts
	facts.Design.ProjectID = "foreign"
	if _, err = Resolve(request, facts, v.Rules); err == nil {
		t.Fatal("foreign design facts authorized")
	}
	facts = v.Facts
	facts.Canvas.ProjectID = "foreign"
	if _, err = Resolve(request, facts, v.Rules); err == nil {
		t.Fatal("foreign canvas accepted")
	}
	json.Unmarshal(before, &facts)
	result, err := Resolve(request, facts, v.Rules)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(facts)
	if string(before) != string(after) || string(request.Arguments) != string(original) {
		t.Fatal("mutated caller inputs")
	}
	result.Request.Arguments[0] = '!'
	result.Request.ExplicitFields[0] = "mutated"
	result.SubmittedFields[0] = "mutated"
	if string(request.Arguments) != string(original) || request.ExplicitFields[0] == "mutated" {
		t.Fatal("returned caller buffers")
	}
}
