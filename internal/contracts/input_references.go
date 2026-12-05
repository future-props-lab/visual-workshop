package contracts

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"
)

// The field set comes from this provider's exact embedded snapshot declaration;
// adding an input field cannot silently leave capture using an older list.
var inputReferenceFields = sync.OnceValues(func() ([]string, error) {
	var declaration struct {
		Definitions map[string]struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(canvasSchema, &declaration); err != nil {
		return nil, err
	}
	properties := declaration.Definitions["VisualInputReferenceSnapshot"].Properties
	if len(properties) == 0 {
		return nil, fmt.Errorf("input snapshot declaration missing")
	}
	fields := []string{}
	for key := range properties {
		if key != "incoming_edges" && key != "legacy_subject" {
			fields = append(fields, key)
		}
	}
	slices.Sort(fields)
	return fields, nil
})

func InputReferenceFields() ([]string, error) {
	fields, err := inputReferenceFields()
	return slices.Clone(fields), err
}
func InputReferenceSnapshot(raw json.RawMessage) (json.RawMessage, error) {
	bundle, err := canvas()
	if err != nil {
		return nil, err
	}
	return bundle.Project("VisualInputReferenceSnapshot", raw)
}

// InputVersionCanvas preserves declared float wire values for future original
// operation fingerprints; graph and provider semantic rules remain in project.
func InputVersionCanvas(raw json.RawMessage) (json.RawMessage, error) {
	bundle, err := canvas()
	if err != nil {
		return nil, err
	}
	normalized, err := bundle.NormalizePython("VisualCanvasDocumentPutIn", raw)
	if err != nil {
		return nil, err
	}
	return bundle.Project("VisualCanvasDocumentPutIn", normalized)
}
