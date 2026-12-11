package generation

import (
	"bytes"
	"encoding/json"
	"math"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/coregeneration"
)

func requestBytes(request protocol.Execution) ([]byte, error) {
	raw, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	var detached protocol.Execution
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&detached); err != nil {
		return nil, err
	}
	if err := detached.Normalize(); err != nil {
		return nil, err
	}
	return json.Marshal(detached)
}

// CheckTaskReceipt checks the exact bound Core request, not merely a terminal
// task status. It grants no publication permission: the original actor, local
// task/project and result originals must still be checked by their owners.
// confirmed=false deliberately preserves interrupted/cancelled nil-outcome
// facts as unknown, even when the outer status looks terminal.
func CheckTaskReceipt(record dispatch.Record, task protocol.Task) (confirmed bool, err error) {
	bad := func() (bool, error) {
		return false, fault.New(409, "generation_task_receipt_conflict", "Core任务回执与原生成请求不一致")
	}
	if record.Envelope.Schema != 2 || record.Owner == "" || record.ID == "" || record.TaskID == "" || record.TaskID != task.ID || record.Envelope.Request.ApplicationID != coregeneration.ApplicationID || record.Envelope.Request.RequestID != record.ID || record.Envelope.Request.SessionID == "" || record.Envelope.Request.Kind != "model" {
		return bad()
	}
	a, ea := requestBytes(record.Envelope.Request)
	b, eb := requestBytes(task.Request)
	if ea != nil || eb != nil || !bytes.Equal(a, b) {
		return bad()
	}
	if task.Outcome == nil {
		return false, nil
	}
	o := task.Outcome
	if (o.Status != "completed" && o.Status != "failed") || o.RecordedAt <= 0 || math.IsNaN(o.RecordedAt) || math.IsInf(o.RecordedAt, 0) || len(o.Result) > 0 && !json.Valid(o.Result) {
		return bad()
	}
	if o.Status == "completed" && (len(o.Result) == 0 || bytes.Equal(bytes.TrimSpace(o.Result), []byte("null"))) {
		return bad()
	}
	return true, nil
}
