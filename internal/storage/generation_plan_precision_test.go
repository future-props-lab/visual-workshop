package storage

import (
	"context"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
	"strings"
	"testing"
)

func TestSubmittedSnapshotLargeOutputVersionKeepsProvenance(t *testing.T) {
	s, id := generationCanvasFixture(t)
	if _, err := s.db.Exec(`UPDATE visual_node_outputs SET version=9007199254740993 WHERE id='final'`); err != nil {
		t.Fatal(err)
	}
	raw := generationRequest(t, 0)
	snapshot, err := s.PrepareGenerationSnapshot(context.Background(), "owner", id, raw, generationinput.DefaultRules())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(snapshot.InputRevision), `"version":9007199254740993`) {
		t.Fatal("frozen provenance lost original integer", string(snapshot.InputRevision))
	}
	request, err := generationinput.Normalize(raw)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := generation.Build(id, protocol.GenerationModel{ModelID: "picture-model", ProviderID: "provider", ProviderKind: "kind", ModelSlug: "slug"}, request, snapshot, 4)
	if err != nil {
		t.Fatal(err)
	}
	tasks, _ := plan.Tasks()
	for _, task := range tasks {
		if !strings.Contains(string(task.InputRevision), `"version":9007199254740993`) {
			t.Fatal("task lost provenance", string(task.InputRevision))
		}
	}
	payloads, _ := plan.Payloads()
	for _, payload := range payloads {
		if !strings.Contains(string(payload), `"version":9007199254740993`) {
			t.Fatal("payload lost provenance", string(payload))
		}
	}
	snapshot.Resolved.Inputs[0].Version = new(int64)
	fresh, _ := plan.Tasks()
	if string(fresh[0].InputRevision) != string(tasks[0].InputRevision) {
		t.Fatal("pointer clone corrupted plan")
	}
}
