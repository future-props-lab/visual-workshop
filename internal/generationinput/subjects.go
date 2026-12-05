package generationinput

import (
	"strconv"
	"strings"
)

func jsonInt(n int64) string { return strconv.FormatInt(n, 10) }
func orderReferences(order any, images []string, inputs []Input) []string {
	byKey := map[string]string{}
	contains := map[string]bool{}
	for _, id := range images {
		byKey["asset:"+id] = id
		contains[id] = true
	}
	for _, input := range inputs {
		if input.AssetID != nil {
			byKey["edge:"+input.EdgeID] = *input.AssetID
		} else {
			delete(byKey, "edge:"+input.EdgeID)
		}
	}
	result := []string{}
	if keys, ok := order.([]any); ok {
		for _, raw := range keys {
			key, _ := raw.(string)
			if id := byKey[key]; contains[id] {
				result = append(result, id)
			}
		}
	}
	return unique(append(result, images...))
}
func compileSubjects(raw any, images []string, inputs []Input) string {
	subjects, _ := raw.(map[string]any)
	targets := []string{}
	for _, id := range images {
		keys := []string{}
		for _, input := range inputs {
			if input.AssetID != nil && *input.AssetID == id {
				keys = append(keys, "edge:"+input.EdgeID)
			}
		}
		keys = append(keys, "asset:"+id)
		for _, key := range keys {
			if target, ok := subjects[key].(string); ok && target != "" {
				targets = append(targets, target)
				break
			}
		}
	}
	return strings.Join(targets, ", ")
}
