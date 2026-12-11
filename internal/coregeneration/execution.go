// Package coregeneration adapts frozen inputs and controls reference uploads
// through the public Core protocol. It owns no model driver or paid task queue;
// current resource permissions and durable business facts belong to its ports.
package coregeneration

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
	"github.com/google/uuid"
)

const ApplicationID = "dsh-visual-workshop"

var identity = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func invalid() error {
	return fault.New(409, "generation_preparation_conflict", "生成输入、模型选择或原件回执不匹配")
}
func decode(raw json.RawMessage) (map[string]any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value map[string]any
	var extra any
	if d.Decode(&value) != nil || value == nil || d.Decode(&extra) != io.EOF {
		return nil, invalid()
	}
	return value, nil
}
func text(value any) string { s, _ := value.(string); return s }

// ReferenceIDs describes all originals required by the resolved payload, even
// when a top-level provider parameter was originally omitted by the user.
func ReferenceIDs(request generationinput.Request) ([]string, error) {
	values, err := decode(request.Arguments)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, field := range []string{"reference_asset_id", "first_frame_asset_id", "last_frame_asset_id"} {
		if id := text(values[field]); id != "" {
			ids[id] = true
		}
	}
	for _, field := range []string{"reference_asset_ids", "audio_asset_ids", "video_asset_ids"} {
		if values[field] == nil {
			continue
		}
		list, ok := values[field].([]any)
		if !ok {
			return nil, invalid()
		}
		for _, raw := range list {
			id, ok := raw.(string)
			if !ok || id == "" {
				return nil, invalid()
			}
			ids[id] = true
		}
	}
	if len(ids) > 64 {
		return nil, invalid()
	}
	out := make([]string, 0, len(ids))
	for id := range ids {
		if !identity.MatchString(id) {
			return nil, invalid()
		}
		out = append(out, id)
	}
	slices.Sort(out)
	return out, nil
}

// PrepareExecution uses only original explicit fields as provider parameters.
// Resource facts must come from verified uploads of the same frozen originals;
// this pure adapter cannot prove that fact and grants no execution permission.
func PrepareExecution(project, task string, selection protocol.GenerationModel, request generationinput.Request, resources map[string]protocol.Resource) (protocol.Execution, error) {
	var out protocol.Execution
	parsed, err := uuid.Parse(task)
	if err != nil || parsed.Version() != 4 || parsed.String() != task || !identity.MatchString(project) {
		return out, invalid()
	}
	arguments, err := decode(request.Arguments)
	if err != nil {
		return out, err
	}
	kind := text(arguments["kind"])
	capability := map[string]string{"image": "image_generation", "video": "video_generation", "audio": "audio_generation"}[kind]
	if capability == "" || text(arguments["model_id"]) != selection.ModelID || selection.ProviderID == "" || selection.ProviderKind == "" || selection.ModelSlug == "" {
		return out, invalid()
	}
	ids, err := ReferenceIDs(request)
	if err != nil {
		return out, err
	}
	if len(ids) != len(resources) {
		return out, invalid()
	}
	mapped := map[string]string{}
	outputs := []string{}
	for _, id := range ids {
		resource, ok := resources[id]
		if !ok || resource.ID == "" || (resource.ApplicationID != ApplicationID && resource.ApplicationID != "core") {
			return out, invalid()
		}
		mapped[id] = resource.ID
		outputs = append(outputs, resource.ID)
	}
	slices.Sort(outputs)
	outputs = slices.Compact(outputs)
	explicit := map[string]bool{}
	for _, field := range request.ExplicitFields {
		if _, ok := arguments[field]; !ok || explicit[field] {
			return out, invalid()
		}
		explicit[field] = true
	}
	parameters := map[string]any{}
	for field, value := range arguments {
		if !explicit[field] || value == nil || slices.Contains([]string{"kind", "model_id", "prompt", "canvas_node_id", "expected_canvas_revision", "omitted_asset_ids"}, field) {
			continue
		}
		if field == "workflow_parameters" {
			workflow, ok := value.(map[string]any)
			if !ok {
				return out, invalid()
			}
			clean := map[string]any{}
			for key, item := range workflow {
				if item != nil {
					clean[key] = item
				}
			}
			value = clean
		}
		if strings.HasSuffix(field, "_asset_ids") {
			list, ok := value.([]any)
			if !ok {
				return out, invalid()
			}
			result := make([]string, 0, len(list))
			for _, raw := range list {
				id, ok := mapped[text(raw)]
				if !ok {
					return out, invalid()
				}
				result = append(result, id)
			}
			value = result
		} else if strings.HasSuffix(field, "_asset_id") && text(value) != "" {
			id, ok := mapped[text(value)]
			if !ok {
				return out, invalid()
			}
			value = id
		}
		parameters[field] = value
	}
	out = protocol.Execution{RequestID: task, ApplicationID: ApplicationID, SessionID: project, Kind: "model", Capability: capability, ConnectionID: selection.ProviderID, Model: selection.ModelSlug, Prompt: text(arguments["prompt"]), Parameters: parameters, ResourceIDs: outputs}
	return out, nil
}
