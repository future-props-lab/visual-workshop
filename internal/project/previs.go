package project

import (
	"encoding/json"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

const previsModelPrefix = "assets/project-models/"

func previsModelPath(path string) (string, bool) {
	if !strings.HasPrefix(path, previsModelPrefix) || !strings.HasSuffix(path, ".glb") {
		return "", false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(path, previsModelPrefix), ".glb")
	return id, id != ""
}

// ValidatePrevisDocument rejects external handles and non-project models.
func ValidatePrevisDocument(document json.RawMessage) error {
	var value map[string]any
	if len(document) == 0 || json.Unmarshal(document, &value) != nil || value == nil {
		return fault.New(422, "validation_error", "预演场景文档必须是对象")
	}
	pending := []any{value}
	for len(pending) > 0 {
		item := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if rawAsset, ok := object["asset"].(map[string]any); ok {
			for _, key := range []string{"url", "provider", "kiln", "sourceUrl", "thumbnail"} {
				if truthy(rawAsset[key]) {
					return fault.New(422, "validation_error", "只支持内置预演素材和已上传的项目模型")
				}
			}
			if path, _ := rawAsset["path"].(string); path != "" {
				kind, _ := rawAsset["kind"].(string)
				if _, ok := previsModelPath(path); !ok || kind != "model" || truthy(rawAsset["model"]) || truthy(rawAsset["blueprint"]) || truthy(rawAsset["recipe"]) {
					return fault.New(422, "validation_error", "项目预演模型引用无效")
				}
			}
		}
		for _, child := range object {
			pending = append(pending, child)
		}
	}
	return nil
}

func truthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case float64:
		return v != 0
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	}
	return true
}

// ScriptShotIDs lists every shot identity in the stored episode document.
func ScriptShotIDs(episodes json.RawMessage) []string {
	var list []map[string]any
	if len(episodes) == 0 || json.Unmarshal(episodes, &list) != nil {
		return nil
	}
	out := []string{}
	for _, episode := range list {
		scenes, _ := episode["scenes"].([]any)
		for _, rawScene := range scenes {
			scene, _ := rawScene.(map[string]any)
			shots, _ := scene["shots"].([]any)
			for _, rawShot := range shots {
				shot, _ := rawShot.(map[string]any)
				if id, _ := shot["id"].(string); id != "" {
					out = append(out, id)
				}
			}
		}
	}
	return out
}
