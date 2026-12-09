package generationinput

import (
	"encoding/json"
	"testing"
)

func TestOmittedCanvasMaterialIsNotReintroducedAndEdgesArePreserved(t *testing.T) {
	for _, v := range readOracle(t).Resolution {
		if v.Name != "legacy final image" {
			continue
		}
		body, _ := decode(v.Body)
		body["mode"] = "text"
		body["omitted_asset_ids"] = []string{"asset"}
		raw, _ := json.Marshal(body)
		request, err := Normalize(raw)
		if err != nil {
			t.Fatal(err)
		}
		before, _ := json.Marshal(v.Facts)
		result, err := Resolve(request, v.Facts, v.Rules)
		if err != nil {
			t.Fatal(err)
		}
		args, _ := decode(result.Request.Arguments)
		if len(array(args, "reference_asset_ids")) != 0 || len(result.Inputs) != 0 {
			t.Fatal("excluded edge input returned", string(result.Request.Arguments), result.Inputs)
		}
		after, _ := json.Marshal(v.Facts)
		if string(before) != string(after) {
			t.Fatal("canvas edge mutated")
		}
		return
	}
	t.Fatal("missing canvas fixture")
}
func TestDedicatedModelParametersRemainTypedAndDoNotBecomeLocalIDs(t *testing.T) {
	request, err := Normalize(json.RawMessage(`{"kind":"video","model_id":"model","prompt":"test","mode":"text","model_parameters":{"duration":6,"resolution":"768p竖","workflow_mode":"高质模式","seed":42},"omitted_asset_ids":["video"]}`))
	if err != nil {
		t.Fatal(err)
	}
	value, _ := decode(request.Arguments)
	params, ok := value["model_parameters"].(map[string]any)
	if !ok || params["resolution"] != "768p竖" || params["workflow_mode"] != "高质模式" {
		t.Fatal(string(request.Arguments))
	}
}
