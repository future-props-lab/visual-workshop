package storage

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/future-props-lab/visual-workshop/internal/project"
)

func TestCanvasDependencyFactsAreAccountBoundAndDoNotChangeHistory(t *testing.T) {
	s := fixture(t)
	p := createCanvasProject(t, s)
	ctx := context.Background()
	for _, card := range []struct{ id, owner string }{{"owned-card", "owner"}, {"foreign-card", "other"}, {"unrequested-card", "owner"}} {
		if _, err := s.db.Exec(`INSERT INTO visual_asset_cards(id,owner_user_id,revision,data,media_projects) VALUES(?,?,2,'{"kind":"character","adopted_asset_id":"image"}','{}')`, card.id, card.owner); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec(`INSERT INTO visual_generation_tasks(id,owner_user_id,project_id,provider_kind,generation_kind,provider_name,model_slug,request_payload,status,progress,revision,created_at,updated_at) VALUES('task','owner',?,'synthetic','video','Synthetic','none','{}','pending',0,0,?,?)`, p.ID, stamp(), stamp()); err != nil {
		t.Fatal(err)
	}
	original := `{"references":{"incoming_edges":[{"source_node_id":"old"}]}}`
	if _, err := s.db.Exec(`INSERT INTO visual_node_outputs(id,project_id,node_id,version,kind,source,source_key,input_snapshot,input_revision,is_final,created_at) VALUES('out',?,'v',1,'video','uploaded','original','[]',?,1,?)`, p.ID, original, stamp()); err != nil {
		t.Fatal(err)
	}
	current, err := s.Canvas(ctx, "owner", p.ID)
	if err != nil {
		t.Fatal(err)
	}
	next := current
	next.Cards = []string{"owned-card", "foreign-card"}
	next.Nodes = json.RawMessage(`[{"id":"v","kind":"video","generation_task_id":"task"}]`)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	facts, err := canvasDependencies(ctx, tx, "owner", current, next)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if len(facts.Cards) != 1 || facts.Cards["owned-card"].Revision != 2 || facts.Tasks["task"].ProjectID != p.ID || len(facts.Outputs) != 1 || string(facts.Outputs[0].InputRevision) != original {
		t.Fatal("wrong scope or historical facts", facts)
	}
	if err := project.ValidateCanvasDependencies(current, next, facts); err == nil {
		t.Fatal("other account's card admitted")
	}
	if _, err := canvasDependencies(ctx, s.db, "other", current, next); err == nil {
		t.Fatal("other account queried private project facts")
	}
	var read string
	if err := s.db.QueryRow(`SELECT input_revision FROM visual_node_outputs WHERE id='out'`).Scan(&read); err != nil || read != original {
		t.Fatal("query rewrote history", read, err)
	}
}
