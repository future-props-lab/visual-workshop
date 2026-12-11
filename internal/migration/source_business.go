// Package migration owns offline Visual business preservation. A staged whole
// database is NOT an account database, an activation proof, or task authority.
package migration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/schema"
)

const SourceBusinessRevision = "ef9839797833729c62b7e01eadba1ae323ec03dd"
const SourceBusinessPath = ".runtime/independent-services/targets/visual/service.db"
const sourceBusinessProvider = "dsh-visual-workshop"
const sourceBusinessLimit int64 = 16 << 30 // Explicit disk bound; source is >6 GiB. Streaming, not a heap limit.
const sourceManifestLimit int64 = 64 << 20
const sourceLedgerLength = 25

var ErrSourceBusiness = errors.New("Visual 来源、暂存或回执未确认；保留证据并阻止发布")

// SourceBusinessFailure contains only a fixed code location, never source
// paths, account identifiers, SQL values or underlying private diagnostics.
type SourceBusinessFailure struct {
	Phase string
	cause error
}

func (e *SourceBusinessFailure) Error() string { return "Visual source verification: " + e.Phase }
func (e *SourceBusinessFailure) Unwrap() error { return e.cause }

// FileEvidence is supplied by the approved freeze coordinator. SHA256 is the
// FULL lowercase digest. The leaf actually hashes both files and verifies the
// fixed DB entry inside that exact manifest; this DTO alone grants no authority.
type FileEvidence struct {
	Path   string
	Bytes  int64
	SHA256 string
}
type SourceBusinessRequest struct {
	SnapshotRoot     string
	Manifest         FileEvidence
	Database         FileEvidence
	SourceRevision   string
	BundleID         string // canonical SHA256 of the approved bundle manifest
	TargetInstanceID string // opaque binding, not authorization
	StageRoot        string // NEW private leaf; its parent must already exist and be private
}
type SourceBusinessPlan struct {
	Provider          string   `json:"provider"`
	BundleID          string   `json:"bundle_id"`
	TargetInstanceID  string   `json:"target_instance_id"`
	SourceRevision    string   `json:"source_revision"`
	SourceSHA256      string   `json:"source_sha256"`
	SourceBytes       int64    `json:"source_bytes"`
	ReferenceComplete bool     `json:"reference_complete"`
	Blockers          []string `json:"blockers"`
}
type SourceBusinessReceipt struct {
	DatabaseReferences *SourceBusinessReferenceProof `json:"database_references,omitempty"`
	Version            int                           `json:"version"`
	Plan               SourceBusinessPlan            `json:"plan"`
	TargetSHA256       string                        `json:"target_sha256"`
	TargetBytes        int64                         `json:"target_bytes"`
	RegistrySHA256     string                        `json:"registry_sha256"`
	Tables             map[string]int64              `json:"tables"`
	State              string                        `json:"state"` // preserved_only: deliberately never ready/published
}

func sourcePlan(r SourceBusinessRequest) (SourceBusinessPlan, error) {
	if r.SourceRevision != SourceBusinessRevision || !digest(r.BundleID) || r.BundleID != r.Manifest.SHA256 || !digest(r.Database.SHA256) || r.Database.Bytes <= 0 || r.Database.Bytes > sourceBusinessLimit || r.Manifest.Bytes <= 0 || r.Manifest.Bytes > sourceManifestLimit || !safeID(r.TargetInstanceID) {
		return SourceBusinessPlan{}, ErrSourceBusiness
	}
	root, e := filepath.Abs(r.SnapshotRoot)
	if e != nil || root != r.SnapshotRoot || filepath.Clean(root) != root {
		return SourceBusinessPlan{}, ErrSourceBusiness
	}
	if r.Database.Path != filepath.Join(root, filepath.FromSlash(SourceBusinessPath)) {
		return SourceBusinessPlan{}, ErrSourceBusiness
	}
	return SourceBusinessPlan{Provider: sourceBusinessProvider, BundleID: r.BundleID, TargetInstanceID: r.TargetInstanceID, SourceRevision: r.SourceRevision, SourceSHA256: r.Database.SHA256, SourceBytes: r.Database.Bytes, Blockers: []string{"account_projection_required", "asset_reference_closure_incomplete", "assets_rendering_and_sidefiles_required", "coordinator_publication_required"}}, nil
}
func safeID(v string) bool {
	if len(v) < 1 || len(v) > 128 {
		return false
	}
	for _, c := range v {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
func digest(v string) bool {
	b, e := hex.DecodeString(v)
	return e == nil && len(b) == 32 && strings.ToLower(v) == v
}
func registryDigest() string {
	b, _ := json.Marshal(schema.Registries()["visual"])
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// PlanSourceBusiness verifies the actual approved manifest and actual DB bytes,
// without writing anything. Ledger/integrity verification requires Stage's
// independently held private copy; Plan never claims those checks completed.
func PlanSourceBusiness(ctx context.Context, r SourceBusinessRequest) (SourceBusinessPlan, error) {
	p, e := sourcePlan(r)
	if e != nil {
		return p, e
	}
	if e = verifyManifest(ctx, r); e != nil {
		return p, e
	}
	h, e := openSource(r.Database, true)
	if e != nil {
		return p, e
	}
	defer h.f.Close()
	if e = h.copy(ctx, io.Discard, r.Database); e != nil {
		return p, e
	}
	return p, nil
}

// StageSourceBusiness reserves one private leaf, preserves the EXACT source DB,
// then explicitly upgrades a separate copy with Visual's registered migrations.
// It never opens the frozen source with SQLite. Failure leaves intent/partial
// bytes; a retry may ONLY verify a complete receipt, never repeat or overwrite.
func StageSourceBusiness(ctx context.Context, r SourceBusinessRequest) (SourceBusinessReceipt, error) {
	p, e := sourcePlan(r)
	if e != nil {
		return SourceBusinessReceipt{}, e
	}
	if e = verifyManifest(ctx, r); e != nil {
		return SourceBusinessReceipt{}, e
	}
	if e = ctx.Err(); e != nil {
		return SourceBusinessReceipt{}, e
	}
	if _, e = privatefile.CheckRoot(filepath.Dir(r.StageRoot)); e != nil {
		return SourceBusinessReceipt{}, ErrSourceBusiness
	}
	if !filepath.IsAbs(r.StageRoot) || filepath.Clean(r.StageRoot) != r.StageRoot || inside(r.SnapshotRoot, r.StageRoot) || inside(r.StageRoot, r.SnapshotRoot) {
		return SourceBusinessReceipt{}, ErrSourceBusiness
	}
	if e = os.Mkdir(r.StageRoot, 0700); os.IsExist(e) {
		return VerifySourceBusiness(ctx, r)
	} else if e != nil {
		return SourceBusinessReceipt{}, ErrSourceBusiness
	}
	if e = syncDir(filepath.Dir(r.StageRoot)); e != nil {
		return SourceBusinessReceipt{}, e
	}
	root, e := holdRoot(r.StageRoot)
	if e != nil {
		return SourceBusinessReceipt{}, e
	}
	defer root.Close()
	if e = writeExclusive(r.StageRoot, "intent.json", p); e != nil {
		return SourceBusinessReceipt{}, e
	}
	h, e := openSource(r.Database, true)
	if e != nil {
		return SourceBusinessReceipt{}, e
	}
	defer h.f.Close()
	if e = copyExclusive(ctx, h, r.Database, filepath.Join(r.StageRoot, "source.db")); e != nil {
		return SourceBusinessReceipt{}, e
	}
	original := filepath.Join(r.StageRoot, "source.db")
	db, e := openCheckedDB(ctx, original, true)
	if e != nil {
		return SourceBusinessReceipt{}, e
	}
	e = sqlite.Check(ctx, db, "visual", schema.Registries()["visual"][:sourceLedgerLength])
	var tables map[string]int64
	if e == nil {
		tables, e = checkBusiness(ctx, db)
	}
	closeErr := db.Close()
	if e != nil || closeErr != nil {
		return SourceBusinessReceipt{}, ErrSourceBusiness
	}
	if e = root.check(); e != nil {
		return SourceBusinessReceipt{}, e
	}
	if e = os.Mkdir(filepath.Join(r.StageRoot, "visual"), 0700); e != nil {
		return SourceBusinessReceipt{}, ErrSourceBusiness
	}
	target := filepath.Join(r.StageRoot, "visual", "service.db")
	saved, e := openSource(FileEvidence{original, r.Database.Bytes, r.Database.SHA256}, true)
	if e != nil {
		return SourceBusinessReceipt{}, e
	}
	e = copyExclusive(ctx, saved, r.Database, target)
	saved.f.Close()
	if e != nil {
		return SourceBusinessReceipt{}, e
	}
	db, e = openCheckedDB(ctx, target, false)
	if e != nil {
		return SourceBusinessReceipt{}, e
	}
	e = sqlite.Apply(ctx, db, "visual", schema.Registries()["visual"])
	if e == nil {
		e = sqlite.Check(ctx, db, "visual", schema.Registries()["visual"])
	}
	if e == nil {
		_, e = checkBusiness(ctx, db)
	}
	closeErr = db.Close()
	if e != nil || closeErr != nil {
		return SourceBusinessReceipt{}, ErrSourceBusiness
	}
	if e = root.check(); e != nil {
		return SourceBusinessReceipt{}, e
	}
	ev, e := fileHash(ctx, target)
	if e != nil {
		return SourceBusinessReceipt{}, e
	}
	if e = syncDir(filepath.Dir(target)); e != nil {
		return SourceBusinessReceipt{}, e
	}
	proof, e := sourceReferenceProof(ctx, r)
	if e != nil {
		return SourceBusinessReceipt{}, e
	}
	out := SourceBusinessReceipt{Version: 2, DatabaseReferences: &proof, Plan: p, TargetSHA256: ev.SHA256, TargetBytes: ev.Bytes, RegistrySHA256: registryDigest(), Tables: tables, State: "preserved_only"}
	if e = writeExclusive(r.StageRoot, "receipt.json", out); e != nil {
		return SourceBusinessReceipt{}, e
	}
	if e = root.check(); e != nil {
		return SourceBusinessReceipt{}, e
	}
	return VerifySourceBusiness(ctx, r)
}

// VerifySourceBusiness is read-only and supports restart lookup. Missing,
// damaged, differently bound, or partially committed targets remain blocked.
// It neither repairs a receipt nor reapplies migrations.
func VerifySourceBusiness(ctx context.Context, r SourceBusinessRequest) (_ SourceBusinessReceipt, resultErr error) {
	phase := "request_binding"
	defer func() {
		if resultErr != nil {
			resultErr = &SourceBusinessFailure{phase, resultErr}
		}
	}()
	p, e := sourcePlan(r)
	if e != nil {
		return SourceBusinessReceipt{}, e
	}
	phase = "approved_manifest"
	if e = verifyManifest(ctx, r); e != nil {
		return SourceBusinessReceipt{}, e
	}
	phase = "staging_layout"
	root, e := holdRoot(r.StageRoot)
	if e != nil {
		return SourceBusinessReceipt{}, e
	}
	defer root.Close()
	if e = exactNames(r.StageRoot, []string{"intent.json", "receipt.json", "source.db", "visual"}); e != nil {
		return SourceBusinessReceipt{}, e
	}
	if e = exactNames(filepath.Join(r.StageRoot, "visual"), []string{"service.db"}); e != nil {
		return SourceBusinessReceipt{}, e
	}
	phase = "staging_receipt"
	var intent SourceBusinessPlan
	var out SourceBusinessReceipt
	if readRecord(r.StageRoot, "intent.json", &intent) != nil || readRecord(r.StageRoot, "receipt.json", &out) != nil {
		return out, ErrSourceBusiness
	}
	want, _ := json.Marshal(p)
	got, _ := json.Marshal(intent)
	got2, _ := json.Marshal(out.Plan)
	if string(want) != string(got) || string(want) != string(got2) || (out.Version != 1 && out.Version != 2) || out.State != "preserved_only" || out.RegistrySHA256 != registryDigest() || !digest(out.TargetSHA256) || out.TargetBytes <= 0 || out.TargetBytes > sourceBusinessLimit {
		return SourceBusinessReceipt{}, ErrSourceBusiness
	}
	for _, ev := range []FileEvidence{{filepath.Join(r.StageRoot, "source.db"), r.Database.Bytes, r.Database.SHA256}, {filepath.Join(r.StageRoot, "visual", "service.db"), out.TargetBytes, out.TargetSHA256}} {
		phase = "database_bytes"
		h, e := openSource(ev, true)
		if e != nil {
			return SourceBusinessReceipt{}, e
		}
		e = h.copy(ctx, io.Discard, ev)
		h.f.Close()
		if e != nil {
			return SourceBusinessReceipt{}, e
		}
	}
	for i, path := range []string{filepath.Join(r.StageRoot, "source.db"), filepath.Join(r.StageRoot, "visual", "service.db")} {
		phase = "source_database_open"
		if i == 1 {
			phase = "target_database_open"
		}
		db, e := openCheckedDB(ctx, path, true)
		if e != nil {
			return SourceBusinessReceipt{}, e
		}
		registry := schema.Registries()["visual"]
		if i == 0 {
			registry = registry[:sourceLedgerLength]
		}
		phase = "source_database_structure"
		if i == 1 {
			phase = "target_database_structure"
		}
		e = sqlite.Check(ctx, db, "visual", registry)
		var tables map[string]int64
		if e == nil {
			tables, e = checkBusiness(ctx, db)
		}
		db.Close()
		if e != nil {
			return SourceBusinessReceipt{}, ErrSourceBusiness
		}
		phase = "source_table_counts"
		if i == 1 {
			phase = "target_table_counts"
		}
		for name, n := range out.Tables {
			if tables[name] != n {
				return SourceBusinessReceipt{}, ErrSourceBusiness
			}
		}
		if i == 0 && len(tables) != len(out.Tables) {
			return SourceBusinessReceipt{}, ErrSourceBusiness
		}
	}
	if out.Version == 2 {
		phase = "database_reference_proof"
		proof, err := sourceReferenceProof(ctx, r)
		if err != nil || !sameSourceProof(out.DatabaseReferences, &proof) {
			return SourceBusinessReceipt{}, ErrSourceBusiness
		}
	} else if out.DatabaseReferences != nil {
		return SourceBusinessReceipt{}, ErrSourceBusiness
	}
	phase = "staging_recheck"
	if e = root.check(); e != nil {
		return SourceBusinessReceipt{}, e
	}
	return out, nil
}
func inside(parent, child string) bool {
	rel, e := filepath.Rel(parent, child)
	return e == nil && (rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
