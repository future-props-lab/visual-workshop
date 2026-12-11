package contracts

import (
	"encoding/json"
	"slices"
	"sync"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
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

type outputDraftDeclaration struct {
	Properties map[string]struct {
		Default json.RawMessage `json:"default"`
	} `json:"properties"`
	Required []string `json:"required"`
}

var outputDraftDeclarations = sync.OnceValues(func() (map[string]outputDraftDeclaration, error) {
	var source struct {
		Definitions map[string]outputDraftDeclaration `json:"$defs"`
	}
	err := json.Unmarshal(canvasSchema, &source)
	return source.Definitions, err
})

// OutputDraft applies the original immutable input contract's null/default
// rule without changing a provider request or inventing editor prompt versions.
// Pure media validators remain with the project package.
func OutputDraft(kind string, raw json.RawMessage) (json.RawMessage, error) {
	name := mediaDraftNames[kind]
	if name == "" {
		return nil, fault.New(422, "invalid_input_version", "媒体输入种类无效")
	}
	declarations, err := outputDraftDeclarations()
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return nil, fault.New(422, "invalid_input_version", "原输出输入无效")
	}
	delete(fields, "prompt_versions")
	delete(fields, "active_prompt_version_id")
	declaration := declarations[name]
	for key, field := range declaration.Properties {
		if string(fields[key]) == "null" && !slices.Contains(declaration.Required, key) && len(field.Default) > 0 && string(field.Default) != "null" {
			delete(fields, key)
		}
	}
	// Structural projection temporarily supplies the paired legacy version, then
	// strips it to match the immutable input DTO's declared serialization.
	var text string
	_ = json.Unmarshal(fields["prompt"], &text)
	versions, _ := json.Marshal([]map[string]string{{"id": "v1", "name": "v1", "prompt": text}})
	fields["prompt_versions"] = versions
	fields["active_prompt_version_id"] = json.RawMessage(`"v1"`)
	candidate, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	normalized, err := MediaDraft(kind, candidate)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(normalized, &fields); err != nil {
		return nil, err
	}
	delete(fields, "prompt_versions")
	delete(fields, "active_prompt_version_id")
	return json.Marshal(fields)
}
