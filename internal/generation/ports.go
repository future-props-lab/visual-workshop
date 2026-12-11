package generation

import (
	"encoding/json"
	"fmt"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
)

// StoredIntake is private immutable planning/actor evidence, not a permit to
// upload or execute. Only a newly committed dispatch admission can issue work.
type StoredIntake struct {
	RequestID string
	Plan      Plan
	Actor     apphost.BackgroundJobAuthorization
	Batch     *Batch
	State     string
}

func (StoredIntake) Format(s fmt.State, _ rune)   { fmt.Fprint(s, "<private stored Visual intake>") }
func (StoredIntake) MarshalJSON() ([]byte, error) { return nil, invalid() }

// Admission preserves known local records even when a late authorization or
// readback fails. Permits are returned only for this known fresh admission;
// reading/restoring the stored plan never recreates them.
type Admission struct {
	Records []dispatch.Record
	Permits []*dispatch.IssuePermit
	Result  json.RawMessage
}

func (Admission) Format(s fmt.State, _ rune)   { fmt.Fprint(s, "<private Visual dispatch admission>") }
func (Admission) MarshalJSON() ([]byte, error) { return nil, invalid() }

// Job links an existing native business task to its exact private plan and
// dispatch record. Reading it never reconstructs an IssuePermit.
type Job struct {
	Intake StoredIntake
	Record dispatch.Record
}

func (Job) Format(s fmt.State, _ rune)   { fmt.Fprint(s, "<private native Visual generation job>") }
func (Job) MarshalJSON() ([]byte, error) { return nil, invalid() }
