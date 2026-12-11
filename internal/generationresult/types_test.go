package generationresult

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/protocol"
)

func boundRequest() Request {
	resource := protocol.Resource{ID: "resource", Name: "provider.png", MIMEType: "image/png", SHA256: strings.Repeat("a", 64), ByteSize: 17, ApplicationID: ApplicationID}
	raw, _ := json.Marshal(map[string]any{"resources": []protocol.Resource{resource}, "seed": json.Number("9007199254740993")})
	outcome := &protocol.TaskOutcome{Status: "completed", Result: raw, RecordedAt: 3}
	body, _ := json.Marshal(outcome)
	sum := sha256.Sum256(body)
	return Request{Owner: "owner", Project: "project", TaskID: "task", CoreTaskID: "core-task", OutcomeSHA256: hex.EncodeToString(sum[:]), Resource: resource, Filename: "中文-模型.png", Kind: "image", Outcome: outcome}
}
func TestResultBindingRejectsMissingChangedAndMultipleOutcomeOriginals(t *testing.T) {
	req := boundRequest()
	if err := req.Validate(); err != nil {
		t.Fatal(err)
	}
	tests := []func(*Request){func(r *Request) { r.Outcome = nil }, func(r *Request) { r.OutcomeSHA256 = strings.Repeat("b", 64) }, func(r *Request) { r.Resource.ApplicationID = "dsh-video-editor" }, func(r *Request) { r.Resource.ID = "different" }, func(r *Request) { r.Resource.ByteSize++ }, func(r *Request) { r.Filename = "../escape.png" }, func(r *Request) { r.Kind = "material" }, func(r *Request) { r.Resource.MIMEType = "Image/PNG" }, func(r *Request) { r.Outcome.Status = "failed" }, func(r *Request) {
		raw, _ := json.Marshal(map[string]any{"resources": []protocol.Resource{r.Resource, r.Resource}})
		r.Outcome.Result = raw
		body, _ := json.Marshal(r.Outcome)
		sum := sha256.Sum256(body)
		r.OutcomeSHA256 = hex.EncodeToString(sum[:])
	}}
	for i, change := range tests {
		r := boundRequest()
		change(&r)
		if r.Validate() == nil {
			t.Fatal("invalid bound outcome accepted", i)
		}
	}
	changed := req
	changed.CoreTaskID = "other-core-task"
	if changed.ReceiptID() != req.ReceiptID() {
		t.Fatal("changed Core task evaded the Visual child receipt")
	}
	if a, _ := req.Fingerprint(); a == "" {
		t.Fatal("no binding digest")
	}
	if _, err := json.Marshal(req); err == nil {
		t.Fatal("private request serialized")
	}
	raw, _ := req.PrivateJSON()
	copy, err := ParseRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	copy.Outcome.Result[0] = '!'
	if req.Validate() != nil {
		t.Fatal("private request copy aliases original")
	}
}
func TestResultNewOriginalDisplayNameKeepsSourceExtensionRule(t *testing.T) {
	for filename, want := range map[string]string{"model-1234.png": "model-1234", "中文-PNG.PNG": "中文-PNG", ".hidden": ".hidden", "plain": "plain", "file.": "file.", " name.png ": "name.png"} {
		if got := DefaultDisplayName(filename); got != want {
			t.Fatal(filename, got, want)
		}
	}
}
