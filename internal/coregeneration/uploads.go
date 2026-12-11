package coregeneration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sync"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

const UploadChunkBytes = 1 << 20
const MaxOriginalBytes int64 = 256 << 20
const MaxUploadReferences = 30

// UploadInput is a frozen provider-owned current reference, never an HTTP DTO.
// Authorization is the original browser identity; credentials are not journaled.
type UploadInput struct {
	Owner, Project, Application, AssetID string
	Revision                             int64
	SHA256                               string
	Bytes                                int64
	Name, MIME                           string
	Authorization                        apphost.JobAuthorization
	// BackgroundAuthorization is explicit PrivateJSON from CaptureBackgroundJob.
	// It contains no credential; omission preserves the legacy browser binding.
	BackgroundAuthorization string `json:",omitempty"`
	// AttemptID distinguishes an explicitly new preparation from an old
	// unfinished upload. It never recreates a paid-task execution permit.
	AttemptID string `json:",omitempty"`
}

func (in UploadInput) Key() string {
	parts := []any{in.Owner, in.AssetID, in.Revision, in.SHA256, in.Application, in.Project, in.Authorization}
	if in.BackgroundAuthorization != "" {
		parts = append(parts, "background-job-v1", in.BackgroundAuthorization)
	}
	if in.AttemptID != "" {
		parts = append(parts, "preparation-attempt-v1", in.AttemptID)
	}
	raw, _ := json.Marshal(parts)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func (in UploadInput) valid() bool {
	decoded, e := hex.DecodeString(in.SHA256)
	base := e == nil && len(decoded) == 32 && hex.EncodeToString(decoded) == in.SHA256 && identity.MatchString(in.Owner) && identity.MatchString(in.Project) && identity.MatchString(in.AssetID) && (in.AttemptID == "" || identity.MatchString(in.AttemptID)) && in.Application == ApplicationID && in.Revision >= 0 && in.Bytes > 0 && in.Bytes <= MaxOriginalBytes && in.Name != "" && in.MIME != ""
	if !base {
		return false
	}
	if in.BackgroundAuthorization != "" {
		if in.Authorization != (apphost.JobAuthorization{}) {
			return false
		}
		proof, err := apphost.RestoreBackgroundJobAuthorization(json.RawMessage(in.BackgroundAuthorization))
		if err != nil || !proof.MatchesIdentity(in.Owner, in.Application) {
			return false
		}
		canonical, err := proof.PrivateJSON()
		return err == nil && string(canonical) == in.BackgroundAuthorization
	}
	return in.Authorization.OwnerID == in.Owner && in.Authorization.AccountID != "" && in.Authorization.SessionID != "" && (in.Authorization.Role == "admin" || in.Authorization.Role == "user")
}

// ValidateUploadSet retains the current public Core execution's 30-resource limit.
// It neither admits uploads nor silently truncates an otherwise valid plan.
func ValidateUploadSet(inputs []UploadInput) error {
	if len(inputs) > MaxUploadReferences {
		return uploadConflict()
	}
	ids := map[string]bool{}
	for i, in := range inputs {
		if !in.valid() || ids[in.AssetID] {
			return uploadConflict()
		}
		ids[in.AssetID] = true
		if i > 0 && (in.Owner != inputs[0].Owner || in.Project != inputs[0].Project || in.Application != inputs[0].Application || in.Authorization != inputs[0].Authorization || in.BackgroundAuthorization != inputs[0].BackgroundAuthorization || in.AttemptID != inputs[0].AttemptID) {
			return uploadConflict()
		}
	}
	return nil
}

type UploadOriginal struct {
	Owner, Project, AssetID string
	Revision                int64
	Bytes                   int64
	Name, MIME              string
}

// UploadOriginals is implemented by the Visual provider. Open and Check must
// establish the CURRENT project or current linked-library permission and exact
// revision. Historical pins are not current permission. Returned FDs are private
// anchored originals; no storage path is journaled or exposed by this component.
type UploadOriginals interface {
	Open(context.Context, UploadInput) (*os.File, UploadOriginal, error)
	Check(context.Context, UploadInput) (UploadOriginal, error)
}

func matchesOriginal(in UploadInput, o UploadOriginal) bool {
	return o == (UploadOriginal{in.Owner, in.Project, in.AssetID, in.Revision, in.Bytes, in.Name, in.MIME})
}

type UploadRecord struct {
	Input              UploadInput
	Sequence           int64
	Phase              string // prepared, beginning, uploading, appending, finishing, completed
	UploadID           string
	Offset, PendingEnd int64
	Resource           *protocol.Resource
}

// UploadJournal belongs to the application's explicit business store. Admit
// reports created only AFTER known successful COMMIT. CompareAndSwap verifies
// the full previous record (including binding/sequence) and requires one row;
// uncertain commits return an error, never fabricated success. It must deep-copy
// records, retain unknown evidence, and never mint execution rights on Read.
type UploadJournal interface {
	Admit(context.Context, UploadInput) (UploadRecord, bool, error)
	Read(context.Context, string) (UploadRecord, error)
	CompareAndSwap(context.Context, UploadRecord, UploadRecord) error
}

// UploadCore is a strict subset of the public client. It has no paid Submit API.
type UploadCore interface {
	ApplicationID() string
	BeginUpload(context.Context, string, string, string, int64) (protocol.UploadProgress, error)
	AppendUpload(context.Context, string, string, int64, []byte) (protocol.UploadProgress, error)
	UploadStatus(context.Context, string, string) (protocol.UploadProgress, error)
	FinishUpload(context.Context, string, string) (protocol.Resource, error)
	FindResource(context.Context, string, string, string, string, int64) (*protocol.Resource, error)
}
type Uploads struct {
	Core      UploadCore
	Authority apphost.Authority
	Jobs      *apphost.BackgroundJobs
	Originals UploadOriginals
	Journal   UploadJournal
}
type UploadPermit struct{ state *uploadPermitState }
type uploadPermitState struct {
	mu    sync.Mutex
	u     *Uploads
	input UploadInput
}

func (*UploadPermit) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("上传执行许可不能序列化")
}
func uploadConflict() error {
	return fault.New(409, "generation_original_changed", "生成原件、上传回执或范围不匹配")
}
func uploadUnknown() error {
	return fault.New(503, "generation_upload_unconfirmed", "原上传结果未确认；保留原回执，不自动重新上传")
}
func (u *Uploads) ready(in UploadInput) bool {
	return u != nil && u.Core != nil && u.Authority != nil && u.Originals != nil && u.Journal != nil && in.valid() && u.Core.ApplicationID() == in.Application && (in.BackgroundAuthorization == "" || u.Jobs != nil)
}
func (u *Uploads) fresh(ctx context.Context, token string, in UploadInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if in.BackgroundAuthorization != "" {
		proof, err := apphost.RestoreBackgroundJobAuthorization(json.RawMessage(in.BackgroundAuthorization))
		if err != nil {
			return err
		}
		return proof.Refresh(ctx, u.Jobs, token)
	}
	return in.Authorization.Refresh(ctx, u.Authority, token)
}
func recordValid(r UploadRecord, in UploadInput) bool {
	if r.Input != in || r.Sequence < 0 || r.Offset < 0 || r.Offset > in.Bytes || r.PendingEnd < 0 || r.PendingEnd > in.Bytes {
		return false
	}
	switch r.Phase {
	case "prepared", "beginning":
		return r.UploadID == "" && r.Offset == 0 && r.PendingEnd == 0 && r.Resource == nil
	case "uploading":
		return identity.MatchString(r.UploadID) && r.PendingEnd == 0 && r.Resource == nil
	case "appending":
		return identity.MatchString(r.UploadID) && r.PendingEnd > r.Offset && r.PendingEnd-r.Offset <= UploadChunkBytes && r.Resource == nil
	case "finishing":
		return identity.MatchString(r.UploadID) && r.Offset == in.Bytes && r.PendingEnd == 0 && r.Resource == nil
	case "completed":
		return r.Resource != nil && matchesResource(in, *r.Resource) && r.PendingEnd == 0 && r.Offset == in.Bytes && (r.UploadID == "" || identity.MatchString(r.UploadID))
	default:
		return false
	}
}
func matchesResource(in UploadInput, r protocol.Resource) bool {
	return identity.MatchString(r.ID) && r.ApplicationID == in.Application && r.Name == in.Name && r.MIMEType == in.MIME && r.ByteSize == in.Bytes && r.SHA256 == in.SHA256
}
func (u *Uploads) save(ctx context.Context, before UploadRecord, after UploadRecord) (UploadRecord, error) {
	after.Sequence = before.Sequence + 1
	if err := ValidateUploadTransition(before, after); err != nil {
		return before, err
	}
	if err := u.Journal.CompareAndSwap(ctx, before, after); err != nil {
		return before, err
	}
	return after, nil
}

// ValidateUploadRecord validates only understood journal facts. It establishes
// neither current source access nor an execution permit.
func ValidateUploadRecord(record UploadRecord) error {
	if !record.Input.valid() || !recordValid(record, record.Input) {
		return uploadConflict()
	}
	return nil
}

// ValidateUploadTransition is the common pure CAS rule for the SQL adapter.
// Passing it is not authority: the live uploader or read-only observer must
// still own the operation and have positively observed the corresponding fact.
func ValidateUploadTransition(before, after UploadRecord) error {
	if ValidateUploadRecord(before) != nil || ValidateUploadRecord(after) != nil || before.Input != after.Input || after.Sequence != before.Sequence+1 {
		return uploadConflict()
	}
	if before.Phase == "completed" {
		return uploadConflict()
	}
	if before.UploadID != "" && after.UploadID != before.UploadID {
		return uploadConflict()
	}
	if after.Phase == "completed" {
		return nil
	}
	switch before.Phase {
	case "prepared":
		if after.Phase == "beginning" {
			return nil
		}
	case "beginning":
		if after.Phase == "uploading" && after.Offset == 0 {
			return nil
		}
	case "uploading":
		if after.Phase == "uploading" && after.Offset >= before.Offset {
			return nil
		}
		if after.Phase == "appending" && after.Offset == before.Offset {
			return nil
		}
		if after.Phase == "finishing" && before.Offset == before.Input.Bytes {
			return nil
		}
	case "appending":
		if after.Phase == "uploading" && after.Offset == before.PendingEnd {
			return nil
		}
	case "finishing":
		if after.Phase == "uploading" && after.Offset == before.Input.Bytes {
			return nil
		}
	}
	return uploadConflict()
}
