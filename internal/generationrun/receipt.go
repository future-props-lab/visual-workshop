package generationrun

import (
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/visual-workshop/internal/generation"
)

// CheckTaskReceipt delegates to the provider's pure domain receipt rule.
func CheckTaskReceipt(record dispatch.Record, task protocol.Task) (bool, error) {
	return generation.CheckTaskReceipt(record, task)
}
