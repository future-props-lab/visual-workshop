// Package generationresult publishes an exact, already-confirmed Core result.
// It never admits or repeats a model execution, and owns no Canvas transaction.
package generationresult

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/google/uuid"
)

const ApplicationID = "dsh-visual-workshop"
const MaxBytes int64 = 256 << 20 // current public CopyResource boundary
const Format = "visual-generation-result-v1"

var identity = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
var mimePattern = regexp.MustCompile(`^[a-z0-9.+-]+/[a-z0-9.+-]+$`)
var shaPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

// Request is constructed only after the provider has matched the complete Core
// task to its original private dispatch. It contains no credentials or paths.
type Request struct {
	Owner, Project, TaskID, CoreTaskID string
	OutcomeSHA256                      string
	Resource                           protocol.Resource
	Filename, Kind                     string
	Outcome                            *protocol.TaskOutcome
}

func (Request) Format(s fmt.State, _ rune)   { fmt.Fprint(s, "<private Visual result binding>") }
func (Request) MarshalJSON() ([]byte, error) { return nil, conflict() }
func conflict() error {
	return fault.New(409, "generation_result_conflict", "生成结果与原任务、项目或原件不匹配")
}
func Pending() error {
	return fault.New(503, "generation_result_pending", "生成结果原件发布尚未确认；保留原任务并核对回执")
}

func (r Request) PrivateJSON() ([]byte, error) { type plain Request; return json.Marshal(plain(r)) }
func ParseRequest(raw []byte) (Request, error) {
	type plain Request
	var out plain
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&out) != nil || d.Decode(new(any)) != io.EOF {
		return Request{}, conflict()
	}
	result := Request(out)
	return result, result.Validate()
}
func (r Request) Validate() error {
	for _, id := range []string{r.Owner, r.Project, r.TaskID, r.CoreTaskID, r.Resource.ID} {
		if !identity.MatchString(id) {
			return conflict()
		}
	}
	if !shaPattern.MatchString(r.OutcomeSHA256) || !shaPattern.MatchString(r.Resource.SHA256) || r.Resource.ApplicationID != ApplicationID || r.Resource.ByteSize < 1 || r.Resource.ByteSize > MaxBytes || r.Resource.Name == "" || !mimePattern.MatchString(r.Resource.MIMEType) || len(r.Resource.MIMEType) > 255 || r.Outcome == nil || len(r.Outcome.Result) > 16<<20 || r.Outcome.Status != "completed" || r.Outcome.RecordedAt <= 0 || r.Outcome.Error != nil {
		return conflict()
	}
	if r.Kind != "image" && r.Kind != "video" && r.Kind != "audio" {
		return conflict()
	}
	if r.Filename == "" || !utf8.ValidString(r.Filename) || utf8.RuneCountInString(r.Filename) > 255 || filepath.Base(r.Filename) != r.Filename || strings.ContainsAny(r.Filename, "/\\") {
		return conflict()
	}
	for _, c := range r.Filename {
		if c < 32 {
			return conflict()
		}
	}
	raw, err := json.Marshal(r.Outcome)
	if err != nil {
		return conflict()
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != r.OutcomeSHA256 {
		return conflict()
	}
	var result struct {
		Resources []protocol.Resource `json:"resources"`
	}
	if json.Unmarshal(r.Outcome.Result, &result) != nil || len(result.Resources) != 1 || result.Resources[0] != r.Resource {
		return conflict()
	}
	return nil
}
func (r Request) Fingerprint() (string, error) {
	if err := r.Validate(); err != nil {
		return "", err
	}
	raw, err := r.PrivateJSON()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
func (r Request) ReceiptID() string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(Format+"\x00"+r.Owner+"\x00"+r.TaskID)).String()
}

// DescriptionFingerprint retains the complete Source VisualUpload description.
// The enclosing Go-owned attempt fingerprint additionally binds Core Outcome.
func (r Request) DescriptionFingerprint() (string, error) {
	if err := r.Validate(); err != nil {
		return "", err
	}
	raw, err := jsonio.PythonJSONCompact(map[string]any{"kind": r.Kind, "filename": r.Filename, "mime_type": r.Resource.MIMEType, "byte_size": r.Resource.ByteSize, "content_sha256": r.Resource.SHA256, "composition_batch_id": nil, "generation_task_id": r.TaskID})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

type Published struct {
	Asset     assets.Asset
	ReceiptID string
}

func (Published) MarshalJSON() ([]byte, error) { return nil, conflict() }

type Record struct {
	Request Request
	State   string
	Asset   *assets.Asset
}

func (Record) MarshalJSON() ([]byte, error) { return nil, conflict() }

// Unlike the public assets.Asset JSON, the private row explicitly retains
// custody and scope. It is never returned through an application HTTP DTO.
type storedAsset struct {
	ID                                                           string
	OwnerID                                                      string
	OriginalFilename                                             string
	DisplayName                                                  string
	Kind                                                         string
	MIMEType                                                     string
	ByteSize                                                     int64
	Revision                                                     int64
	StorageKey                                                   string
	StorageVersion                                               int64
	ProjectID, GalgameProjectID, VideoProjectID, MotionProjectID sql.NullString
	FolderID                                                     sql.NullString
	CreatedAt, UpdatedAt                                         string
}
type Repository interface {
	Claim(context.Context, Request) (Record, bool, error)
	Staged(context.Context, Request, assets.Asset) error
	Publish(context.Context, Request, assets.Asset) (Published, error)
	Lookup(context.Context, Request) (*Record, error)
}
type OriginalLease interface {
	Record() assets.Asset
	Close() error
	DiscardKnownRollback(context.Context) error
	Committed(context.Context) error
}
type Originals interface {
	Prepare(context.Context, Request, *os.File) (OriginalLease, error)
	Open(context.Context, string, string) (*os.File, assets.Asset, error)
}
type Core interface {
	CopyResource(context.Context, string, protocol.Resource, int64, io.Writer) error
}

func nullable(value string) sql.NullString { return sql.NullString{String: value, Valid: true} }

func ValidateAsset(r Request, a assets.Asset) error {
	if !identity.MatchString(a.ID) || a.OwnerID != r.Owner || a.ProjectID != nullable(r.Project) || a.GalgameProjectID != (sql.NullString{}) || a.VideoProjectID != (sql.NullString{}) || a.MotionProjectID != (sql.NullString{}) || a.FolderID != (sql.NullString{}) || a.OriginalFilename != r.Filename || a.MIMEType != r.Resource.MIMEType || a.Kind != r.Kind || a.ByteSize != r.Resource.ByteSize || a.Revision != 0 || a.StorageVersion != 2 || !identity.MatchString(strings.TrimSuffix(a.StorageKey, filepath.Ext(a.StorageKey))) || filepath.Base(a.StorageKey) != a.StorageKey || strings.ContainsAny(a.StorageKey, "/\\") || a.CreatedAt == "" || a.UpdatedAt == "" || a.DisplayName == "" {
		return conflict()
	}
	return nil
}
func (r Record) PrivateJSON() ([]byte, error) {
	raw, err := r.Request.PrivateJSON()
	if err != nil {
		return nil, err
	}
	var a *storedAsset
	if r.Asset != nil {
		value := storedAsset(*r.Asset)
		a = &value
	}
	return json.Marshal(struct {
		Format  string          `json:"format"`
		State   string          `json:"state"`
		Request json.RawMessage `json:"request"`
		Asset   *storedAsset    `json:"asset"`
	}{Format, r.State, raw, a})
}
func ParseRecord(raw []byte) (Record, error) {
	var v struct {
		Format  string          `json:"format"`
		State   string          `json:"state"`
		Request json.RawMessage `json:"request"`
		Asset   *storedAsset    `json:"asset"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&v) != nil || d.Decode(new(any)) != io.EOF || v.Format != Format {
		return Record{}, conflict()
	}
	req, err := ParseRequest(v.Request)
	if err != nil {
		return Record{}, err
	}
	var a *assets.Asset
	if v.Asset != nil {
		value := assets.Asset(*v.Asset)
		a = &value
	}
	if v.State != "writing" && v.State != "staged" && v.State != "published" {
		return Record{}, conflict()
	}
	if v.State == "writing" {
		if a != nil {
			return Record{}, conflict()
		}
	} else if a == nil || ValidateAsset(req, *a) != nil {
		return Record{}, conflict()
	}
	return Record{Request: req, State: v.State, Asset: a}, nil
}

// AssetOriginals is the only physical-file adapter. Core's public custody
// primitive owns random storage keys, FD anchoring and rollback deletion.
type AssetOriginals struct{ Store *assets.Store }

func (a AssetOriginals) Prepare(ctx context.Context, r Request, f *os.File) (OriginalLease, error) {
	if a.Store == nil {
		return nil, Pending()
	}
	return a.Store.PrepareOriginal(ctx, assets.OriginalRequest{Owner: r.Owner, RequestID: r.ReceiptID(), Filename: r.Filename, MIME: r.Resource.MIMEType, SHA256: r.Resource.SHA256, ByteSize: r.Resource.ByteSize, MaxBytes: MaxBytes, Placement: assets.Asset{ProjectID: nullable(r.Project)}}, f)
}
func (a AssetOriginals) Open(ctx context.Context, owner, id string) (*os.File, assets.Asset, error) {
	if a.Store == nil {
		return nil, assets.Asset{}, Pending()
	}
	return a.Store.Content(ctx, owner, id)
}

// KnownRollback is a positive no-publication-commit fact; any other SQL error
// retains the prepared original and intent. It does not reset the Claim.
type KnownRollback struct{ Cause error }

func (e *KnownRollback) Error() string {
	return "生成结果发布事务已回滚: " + e.Cause.Error()
}
func (e *KnownRollback) Unwrap() error { return e.Cause }

// DefaultDisplayName follows Source runtime/files/names.py for a new original.
func DefaultDisplayName(filename string) string {
	cleaned := strings.TrimFunc(filename, unicode.IsSpace)
	base := filepath.Base(filename)
	dot := strings.LastIndexByte(base, '.')
	if dot <= 0 || dot == len(base)-1 {
		return cleaned
	}
	extension := base[dot:]
	if len(cleaned) > len(extension) && strings.EqualFold(cleaned[len(cleaned)-len(extension):], extension) {
		stripped := strings.TrimFunc(cleaned[:len(cleaned)-len(extension)], unicode.IsSpace)
		if stripped != "" {
			return stripped
		}
	}
	return cleaned
}
