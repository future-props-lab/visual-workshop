package generation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/future-props-lab/visual-workshop/internal/generationinput"
)

// InputFingerprint binds the user's normalized request, including which fields
// were explicit, before random plan/task IDs or current original facts exist.
// It is only an idempotency comparison, never authority to resume preparation.
func InputFingerprint(owner, project string, original generationinput.Request, batch *Batch) (string, error) {
	if !identifier.MatchString(owner) || !identifier.MatchString(project) || !slices.IsSorted(original.ExplicitFields) {
		return "", invalid()
	}
	if _, err := generationinput.Normalize(original.Arguments); err != nil {
		return "", err
	}
	if batch != nil && ((batch.GridSize != 4 && batch.GridSize != 9) || (batch.GridOutput != "nodes" && batch.GridOutput != "composite")) {
		return "", invalid()
	}
	raw, err := json.Marshal(struct {
		Owner, Project string
		Original       generationinput.Request
		Batch          *Batch
	}{owner, project, original, batch})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
