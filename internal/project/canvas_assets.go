package project

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
)

// CanvasAsset is a provider-owned media expectation, not an Assets permission.
// Repeated references retain order until the retention adapter takes its union.
type CanvasAsset struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

// ExpectedCanvasAssets includes active and inactive input-version materials.
// It consumes normalized nodes; it does not accept caller URLs as resources.
func ExpectedCanvasAssets(nodes []entityedit.Item) ([]CanvasAsset, error) {
	out := []CanvasAsset{}
	for _, node := range nodes {
		kind := nodeString(node, "kind")
		if kind == "text" {
			continue
		}
		id, err := canvasAssetID(node["asset_id"])
		if err != nil {
			return nil, err
		}
		if id != "" {
			out = append(out, CanvasAsset{ID: id, Kind: kind})
		}
		assets, err := draftCanvasAssets(kind, node["generation_draft"])
		if err != nil {
			return nil, err
		}
		out = append(out, assets...)
	}
	return out, nil
}

// ExistingCanvasAssets mirrors the stored-document union, including legacy
// text-node asset fields. Dropping a reference never implies deleting its bytes.
func ExistingCanvasAssets(nodes []entityedit.Item) ([]string, error) {
	ids := map[string]bool{}
	for _, node := range nodes {
		id, err := canvasAssetID(node["asset_id"])
		if err != nil {
			return nil, err
		}
		if id != "" {
			ids[id] = true
		}
		refs, err := draftCanvasAssets(nodeString(node, "kind"), node["generation_draft"])
		if err != nil {
			return nil, err
		}
		for _, ref := range refs {
			ids[ref.ID] = true
		}
	}
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	slices.Sort(out)
	return out, nil
}
func canvasAssetID(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", nil
	}
	var id string
	if json.Unmarshal(raw, &id) != nil {
		return "", canvasError("invalid_canvas_asset", "原画布素材标识不是字符串")
	}
	return id, nil
}
func canvasAssetObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}
	var value map[string]json.RawMessage
	if json.Unmarshal(raw, &value) != nil || value == nil {
		return nil, canvasError("invalid_canvas_asset", "原画布输入版本不是对象")
	}
	return value, nil
}
func draftCanvasAssets(kind string, raw json.RawMessage) ([]CanvasAsset, error) {
	draft, err := canvasAssetObject(raw)
	if err != nil {
		return nil, err
	}
	if draft == nil {
		return nil, nil
	}
	versions := []map[string]json.RawMessage{draft}
	if raw, ok := draft["prompt_versions"]; ok {
		var prompts []map[string]json.RawMessage
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, &prompts) != nil {
			return nil, canvasError("invalid_canvas_asset", "原画布输入版本列表无效")
		}
		for _, prompt := range prompts {
			if prompt == nil {
				return nil, canvasError("invalid_canvas_asset", "原画布输入版本记录无效")
			}
			// Python reference_versions intentionally visits only object snapshots.
			var refs map[string]json.RawMessage
			if json.Unmarshal(prompt["references"], &refs) == nil && refs != nil {
				versions = append(versions, refs)
			}
		}
	}
	out := []CanvasAsset{}
	for _, refs := range versions {
		values, err := canvasDirectReferences(kind, refs)
		if err != nil {
			return nil, err
		}
		out = append(out, values...)
	}

	return out, nil
}

func canvasDirectReferences(kind string, refs map[string]json.RawMessage) ([]CanvasAsset, error) {
	out := []CanvasAsset{}
	for _, field := range []string{"reference_asset_id", "first_frame_asset_id", "last_frame_asset_id"} {
		id, err := canvasAssetID(refs[field])
		if err != nil {
			return nil, err
		}
		if id != "" {
			out = append(out, CanvasAsset{ID: id, Kind: "image"})
		}
	}
	for _, field := range []struct{ name, media string }{{"reference_asset_ids", "image"}, {"audio_asset_ids", "audio"}, {"video_asset_ids", "video"}} {
		media := field.media
		if field.name == "reference_asset_ids" && kind == "audio" {
			media = "audio"
		}
		raw := refs[field.name]
		if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			continue
		}
		var ids []string
		if json.Unmarshal(raw, &ids) != nil {
			return nil, canvasError("invalid_canvas_asset", "原画布输入素材列表无效")
		}
		for _, id := range ids {
			out = append(out, CanvasAsset{ID: id, Kind: media})
		}
	}

	return out, nil
}
