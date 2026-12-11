// Package generationinput normalizes this provider's generation request and
// resolves declared canvas inputs. It grants no execution or persistence rights.
package generationinput

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"io"
	"slices"
	"sync"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/contract"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sourcevalue"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
)

//go:embed schema.json
var schema []byte
var declaration = sync.OnceValues(func() (*contract.Bundle, error) { return contract.New(schema) })
var modelNames = map[string]string{"image": "ImageGenerationTaskCreateIn", "video": "VideoGenerationTaskCreateIn", "audio": "AudioGenerationTaskCreateIn"}

// Arguments include the Source defaults. Field sets separately retain omitted
// versus explicit null; neither they nor normalization authorize a model call.
type Request struct {
	Arguments      json.RawMessage `json:"arguments"`
	ExplicitFields []string        `json:"fields"`
	WorkflowFields []string        `json:"workflow_fields"`
}

func invalid() error {
	return fault.New(422, "validation_error", "生成输入不符合本应用约定")
}
func decode(raw []byte) (map[string]any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var m map[string]any
	if d.Decode(&m) != nil || m == nil {
		return nil, invalid()
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil, invalid()
	}
	return m, nil
}
func fieldNames(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
func stringValue(m map[string]any, key string) string { value, _ := m[key].(string); return value }
func array(m map[string]any, key string) []any        { v, _ := m[key].([]any); return v }
func optional(m map[string]any, key string) bool      { return m[key] != nil }
func duplicate(items []any) bool {
	seen := map[string]bool{}
	for _, v := range items {
		s, ok := v.(string)
		if !ok || seen[s] {
			return true
		}
		seen[s] = true
	}
	return false
}

// Normalize applies exactly the three Source DTOs, including their pure
// field/model validators. Dynamic or unknown payloads are never numerically
// rewritten; only declared typed fields use the shared scalar conversion.
func Normalize(raw json.RawMessage) (Request, error) {
	m, err := decode(raw)
	if err != nil {
		return Request{}, err
	}
	kind := stringValue(m, "kind")
	name := modelNames[kind]
	if name == "" {
		return Request{}, invalid()
	}
	// Source extra=ignore, and fields_set contains only declared properties.
	var source struct {
		Definitions map[string]struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"$defs"`
	}
	if err = json.Unmarshal(schema, &source); err != nil {
		return Request{}, err
	}
	fields := map[string]any{}
	for k, v := range m {
		if _, ok := source.Definitions[name].Properties[k]; ok {
			fields[k] = v
		}
	}
	explicit := fieldNames(fields)
	workflow := []string{}
	if w, ok := fields["workflow_parameters"].(map[string]any); ok {
		workflow = fieldNames(w)
	}
	if err = typedFields(fields, kind); err != nil {
		return Request{}, err
	}
	candidate, _ := json.Marshal(fields)
	bundle, err := declaration()
	if err != nil {
		return Request{}, err
	}
	normalized, err := bundle.NormalizePython(name, candidate)
	if err != nil {
		return Request{}, err
	}
	// Projection does not strip declared null/default values from these models.
	normalized, err = bundle.Project(name, normalized)
	if err != nil {
		return Request{}, err
	}
	m, err = decode(normalized)
	if err != nil {
		return Request{}, err
	}
	m["prompt"] = textutil.Trim(stringValue(m, "prompt"))
	if (kind == "image" || kind == "audio") && m["prompt"] == "" {
		return Request{}, invalid()
	}
	if optional(m, "canvas_node_id") != optional(m, "expected_canvas_revision") {
		return Request{}, invalid()
	}
	if kind == "image" || kind == "audio" {
		if duplicate(array(m, "reference_asset_ids")) {
			return Request{}, invalid()
		}
	}
	if kind == "video" {
		refs := []any{}
		for _, k := range []string{"first_frame_asset_id", "last_frame_asset_id"} {
			if v := stringValue(m, k); v != "" {
				refs = append(refs, v)
			}
		}
		for _, k := range []string{"reference_asset_ids", "audio_asset_ids", "video_asset_ids"} {
			for _, v := range array(m, k) {
				if v != "" {
					refs = append(refs, v)
				}
			}
		}
		if duplicate(refs) {
			return Request{}, invalid()
		}
		hasMedia := len(array(m, "reference_asset_ids"))+len(array(m, "audio_asset_ids"))+len(array(m, "video_asset_ids")) > 0
		first, last := stringValue(m, "first_frame_asset_id"), stringValue(m, "last_frame_asset_id")
		switch stringValue(m, "mode") {
		case "text":
			if m["prompt"] == "" || first != "" || last != "" || hasMedia {
				return Request{}, invalid()
			}
		case "frames":
			if first == "" || hasMedia {
				return Request{}, invalid()
			}
		case "reference":
			if first != "" || last != "" || !optional(m, "canvas_node_id") && !hasMedia {
				return Request{}, invalid()
			}
		}
	}
	if kind == "audio" && stringValue(m, "mode") == "sfx" {
		if utf8.RuneCountInString(stringValue(m, "prompt")) > 2000 || len(array(m, "reference_asset_ids")) > 0 || m["smart_duration"] == false && m["duration"] == nil {
			return Request{}, invalid()
		}
		if n, ok := m["duration"].(json.Number); ok {
			f, _ := n.Float64()
			if f > 10 {
				return Request{}, invalid()
			}
		}
	}
	normalized, err = json.Marshal(m)
	return Request{normalized, explicit, workflow}, err
}
func typedFields(m map[string]any, kind string) error {
	integer := func(v map[string]any, key string) bool {
		if v[key] == nil {
			return true
		}
		n, ok := sourcevalue.Integer(v[key])
		if ok {
			v[key] = n
		}
		return ok
	}
	boolean := func(key string) bool {
		if m[key] == nil {
			return true
		}
		v, ok := sourcevalue.Bool(m[key])
		if ok {
			m[key] = v
		}
		return ok
	}
	if !integer(m, "expected_canvas_revision") {
		return invalid()
	}
	if kind == "image" && !integer(m, "seed") {
		return invalid()
	}
	if kind == "video" || kind == "audio" {
		if !integer(m, "duration") {
			return invalid()
		}
	}
	if kind == "video" {
		if !boolean("watermark") || !boolean("generate_audio") {
			return invalid()
		}
		if w, ok := m["workflow_parameters"].(map[string]any); ok {
			for _, key := range []string{"width", "height", "seed"} {
				if !integer(w, key) {
					return invalid()
				}
			}
			for _, key := range []string{"megapixels", "upscale_factor"} {
				if w[key] != nil {
					v, ok := sourcevalue.Float(w[key])
					if !ok {
						return invalid()
					}
					w[key] = v
				}
			}
		}
	}
	if kind == "audio" {
		if !boolean("smart_duration") {
			return invalid()
		}
		if m["prompt_influence"] != nil {
			v, ok := sourcevalue.Float(m["prompt_influence"])
			if !ok {
				return invalid()
			}
			m["prompt_influence"] = v
		}
	}
	return nil
}
