package generationrun

import (
	"encoding/json"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/visual-workshop/internal/coregeneration"
)

func receiptFixture() (dispatch.Record, protocol.Task) {
	q := protocol.Execution{ApplicationID: coregeneration.ApplicationID, SessionID: "project", RequestID: "request", Kind: "model", ConnectionID: "provider", Model: "model", Capability: "image_generation", Parameters: map[string]any{"seed": json.Number("9007199254740993")}, ResourceIDs: []string{"resource"}}
	r := dispatch.Record{ID: "request", Owner: "owner", Status: "bound", TaskID: "core-task", Envelope: dispatch.Envelope{Schema: 2, Request: q}}
	return r, protocol.Task{ID: "core-task", Request: q, Status: "completed", Outcome: &protocol.TaskOutcome{Status: "completed", RecordedAt: 1, Result: json.RawMessage(`{"resources":[{"id":"result"}]}`)}}
}
func TestGenerationReceiptRequiresExactOriginalRequestAndConfirmedOutcome(t *testing.T) {
	r, task := receiptFixture()
	if confirmed, err := CheckTaskReceipt(r, task); err != nil || !confirmed {
		t.Fatal(err)
	}
	for _, status := range []string{"queued", "processing", "completed", "failed", "cancelled", "interrupted"} {
		r, task := receiptFixture()
		task.Status = status
		task.Outcome = nil
		if confirmed, err := CheckTaskReceipt(r, task); err != nil || confirmed {
			t.Fatal("outer status fabricated an execution outcome", status, err)
		}
	}
	for _, change := range []func(*protocol.Task){
		func(t *protocol.Task) { t.ID = "other" },
		func(t *protocol.Task) { t.Request.SessionID = "other-project" },
		func(t *protocol.Task) { t.Request.ApplicationID = "dsh-other" },
		func(t *protocol.Task) { t.Request.Parameters = map[string]any{"seed": json.Number("9007199254740992")} },
		func(t *protocol.Task) { t.Outcome.RecordedAt = 0 },
		func(t *protocol.Task) { t.Outcome.Result = json.RawMessage(`null`) },
		func(t *protocol.Task) { t.Outcome.Status = "unknown" },
	} {
		r, task := receiptFixture()
		change(&task)
		if confirmed, err := CheckTaskReceipt(r, task); err == nil || confirmed {
			t.Fatal("mismatched/invalid receipt accepted")
		}
	}
	r, task = receiptFixture()
	task.Status = "cancelled"
	if confirmed, err := CheckTaskReceipt(r, task); err != nil || !confirmed {
		t.Fatal("late confirmed result discarded because outer cancellation", err)
	}
}
