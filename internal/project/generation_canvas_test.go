package project

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
)

//go:embed source-node-placement.json
var sourcePlacement []byte

func TestAutomaticGenerationPlacementMatchesActualSource(t *testing.T) {
	var fixture struct {
		Python    string
		SourceSHA string `json:"source_sha256"`
		Cases     []struct {
			Name, Kind string
			Anchor     nodePoint
			Nodes      []entityedit.Item
			Result     nodePoint
			Error      bool
		}
	}
	if err := json.Unmarshal(sourcePlacement, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.Python != "3.13.15" || len(fixture.SourceSHA) != 64 || len(fixture.Cases) != 64 {
		t.Fatal("invalid Source vectors")
	}
	for _, c := range fixture.Cases {
		t.Run(c.Name, func(t *testing.T) {
			got, err := automaticNodePosition(c.Nodes, c.Kind, c.Anchor)
			if (err != nil) != c.Error || err == nil && got != c.Result {
				t.Fatal(got, c.Result, err)
			}
		})
	}
}

func TestGenerationCanvasAttachesAllGridChildrenWithoutMutatingOriginal(t *testing.T) {
	for _, count := range []int{4, 9} {
		current := Canvas{ProjectID: "project", Revision: 7, Nodes: json.RawMessage(`[{"id":"root","kind":"image","title":"原图","category_id":"scene","group":"group","tags":["中文"],"position":{"x":80,"y":80},"asset_id":"old-asset"},{"id":"obstacle","kind":"text","title":"text","position":{"x":432,"y":80}}]`), Edges: json.RawMessage(`[]`)}
		before := bytes.Clone(current.Nodes)
		ids := []string{}
		for i := 0; i < count; i++ {
			ids = append(ids, fmt.Sprintf("task-%d", i))
		}
		out, bindings, err := AttachGenerationCanvas(current, GenerationCanvasInput{Kind: "image", NodeID: "root", ExpectedRevision: 7, BatchID: "batch", GridOutput: "nodes", TaskIDs: ids})
		if err != nil || out.Revision != 8 || len(bindings) != count || bindings[ids[0]] != "root" {
			t.Fatal(err)
		}
		if !bytes.Equal(current.Nodes, before) {
			t.Fatal("rewrote original canvas")
		}
		var nodes []entityedit.Item
		json.Unmarshal(out.Nodes, &nodes)
		if len(nodes) != count+1 || nodeString(nodes[0], "asset_id") != "old-asset" {
			t.Fatal("lost original node facts")
		}
		for i, node := range nodes[2:] {
			if nodeString(node, "kind") != "image" || nodeString(node, "title") != fmt.Sprintf("原图 %d", i+2) || nodeString(node, "group") != "group" || string(node["tags"]) != `["中文"]` || nodeString(node, "generation_task_id") != ids[i+1] || bindings[ids[i+1]] != nodeString(node, "id") {
				t.Fatal("Source child binding differs", node)
			}
		}
		if _, _, err := AttachGenerationCanvas(current, GenerationCanvasInput{Kind: "image", NodeID: "root", ExpectedRevision: 6, TaskIDs: ids[:1]}); err == nil {
			t.Fatal("stale canvas accepted")
		}
		composite, bound, err := AttachGenerationCanvas(current, GenerationCanvasInput{Kind: "image", NodeID: "root", ExpectedRevision: 7, BatchID: "batch", GridOutput: "composite", TaskIDs: ids})
		if err != nil || len(bound) != 0 {
			t.Fatal(err)
		}
		json.Unmarshal(composite.Nodes, &nodes)
		if len(nodes) != 2 || string(nodes[0]["generation_task_id"]) != "null" || nodeString(nodes[0], "generation_batch_id") != "batch" {
			t.Fatal("composite changed child bindings")
		}
	}
}
