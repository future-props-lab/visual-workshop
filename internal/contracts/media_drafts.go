package contracts

import (
	"encoding/json"
	"slices"
	"sync"

	"github.com/future-props-lab/fpl-kit/fault"
)

var mediaDraftNames = map[string]string{"image": "VisualCanvasImageGenerationDraft", "video": "VisualCanvasVideoGenerationDraft", "audio": "VisualCanvasAudioGenerationDraft"}

func MediaDraft(kind string, raw json.RawMessage) (json.RawMessage, error) {
	name := mediaDraftNames[kind]
	if name == "" {
		return nil, fault.New(422, "invalid_input_version", "媒体输入种类无效")
	}
	bundle, err := canvas()
	if err != nil {
		return nil, err
	}
	normalized, err := bundle.NormalizePython(name, raw)
	if err != nil {
		return nil, err
	}
	return bundle.Project(name, normalized)
}

var mediaReferenceFields = sync.OnceValues(func() (map[string][]string, error) {
	fields, err := InputReferenceFields()
	if err != nil {
		return nil, err
	}
	var source struct {
		Definitions map[string]struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"$defs"`
	}
	if err = json.Unmarshal(canvasSchema, &source); err != nil {
		return nil, err
	}
	result := map[string][]string{}
	for kind, name := range mediaDraftNames {
		properties := source.Definitions[name].Properties
		if len(properties) == 0 {
			return nil, fault.New(503, "invalid_contract", "媒体输入声明缺失")
		}
		result[kind] = []string{}
		for _, field := range fields {
			if _, ok := properties[field]; ok {
				result[kind] = append(result[kind], field)
			}
		}
	}
	return result, nil
})

func DraftReferenceFields(kind string) ([]string, error) {
	fields, err := mediaReferenceFields()
	if err != nil {
		return nil, err
	}
	values, ok := fields[kind]
	if !ok {
		return nil, fault.New(422, "invalid_input_version", "媒体输入种类无效")
	}
	return slices.Clone(values), nil
}
