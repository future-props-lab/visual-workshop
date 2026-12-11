package project

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
)

func TestGeneratedInputRebindingRetainsSourceOrderSubjectsAndExactNumbers(t *testing.T) {
	raw := json.RawMessage(`{"id":"revision","kind":"image","draft":{"seed":9007199254740993,"reference_order":["edge:old","asset:kept"],"reference_subjects":{"edge:old":"subject"}},"references":{"incoming_edges":[{"id":"old","target_node_id":"root","source_node_id":"upstream","output_id":"frozen"}],"reference_order":["edge:old"],"reference_subjects":{"edge:old":"subject"}},"resolved_inputs":[{"edge_id":"old","asset_id":"original","future":1.0}],"future":9007199254740993}`)
	before := append([]byte{}, raw...)
	out, err := BindGenerationOutputInput(raw, "child")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, before) || !bytes.Contains(out, []byte("9007199254740993")) || !bytes.Contains(out, []byte(`"future":1.0`)) {
		t.Fatal("immutable source or numbers changed", string(out))
	}
	var value map[string]json.RawMessage
	json.Unmarshal(out, &value)
	var refs map[string]json.RawMessage
	json.Unmarshal(value["references"], &refs)
	var edges []entityedit.Item
	json.Unmarshal(refs["incoming_edges"], &edges)
	id := nodeString(edges[0], "id")
	if id == "old" || nodeString(edges[0], "target_node_id") != "child" {
		t.Fatal("batch child retained parent graph IDs")
	}
	var order []string
	json.Unmarshal(refs["reference_order"], &order)
	if len(order) != 1 || order[0] != "edge:"+id {
		t.Fatal("order not rebound")
	}
	var inputs []entityedit.Item
	json.Unmarshal(value["resolved_inputs"], &inputs)
	if nodeString(inputs[0], "edge_id") != id {
		t.Fatal("resolved input not rebound")
	}
	var draft map[string]json.RawMessage
	json.Unmarshal(value["draft"], &draft)
	var subjects map[string]json.RawMessage
	json.Unmarshal(draft["reference_subjects"], &subjects)
	if len(subjects["edge:"+id]) == 0 {
		t.Fatal("subject not rebound")
	}
	same, err := BindGenerationOutputInput(out, "child")
	if err != nil || !bytes.Equal(same, out) {
		t.Fatal("same target unnecessarily rewrote immutable input")
	}
}
