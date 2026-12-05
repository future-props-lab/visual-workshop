// fpl-migrate-visual is explicit offline business preservation, not a service
// starter, account publisher or task replay command.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/future-props-lab/fpl-kit/privatefile"
	"github.com/future-props-lab/visual-workshop/internal/migration"
)

type evidence struct {
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}
type request struct {
	SnapshotRoot     string   `json:"snapshot_root"`
	Manifest         evidence `json:"manifest"`
	Database         evidence `json:"database"`
	SourceRevision   string   `json:"source_revision"`
	BundleID         string   `json:"bundle_id"`
	TargetInstanceID string   `json:"target_instance_id"`
	StageRoot        string   `json:"stage_root"`
}
type report struct {
	OK                 bool                                    `json:"ok"`
	Activated          bool                                    `json:"activated"`
	State              string                                  `json:"state"`
	SourceSHA256       string                                  `json:"source_sha256,omitempty"`
	TargetSHA256       string                                  `json:"target_sha256,omitempty"`
	Tables             int                                     `json:"table_count,omitempty"`
	Rows               int64                                   `json:"row_count,omitempty"`
	DatabaseReferences *migration.SourceBusinessReferenceProof `json:"database_references,omitempty"`
}

func approved(path string) (migration.SourceBusinessRequest, error) {
	var in request
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return migration.SourceBusinessRequest{}, migration.ErrSourceBusiness
	}
	parent := filepath.Dir(path)
	d, e := privatefile.OpenDirectory(filepath.Dir(parent), filepath.Base(parent), false)
	if e != nil {
		return migration.SourceBusinessRequest{}, migration.ErrSourceBusiness
	}
	defer d.Close()
	f, e := d.Open(filepath.Base(path), 32<<10)
	if e != nil {
		return migration.SourceBusinessRequest{}, migration.ErrSourceBusiness
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || st.Mode().Perm()&0077 != 0 {
		return migration.SourceBusinessRequest{}, migration.ErrSourceBusiness
	}
	decoder := json.NewDecoder(io.LimitReader(f, (32<<10)+1))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&in) != nil {
		return migration.SourceBusinessRequest{}, migration.ErrSourceBusiness
	}
	var rest any
	if decoder.Decode(&rest) != io.EOF {
		return migration.SourceBusinessRequest{}, migration.ErrSourceBusiness
	}
	return migration.SourceBusinessRequest{SnapshotRoot: in.SnapshotRoot, Manifest: migration.FileEvidence(in.Manifest), Database: migration.FileEvidence(in.Database), SourceRevision: in.SourceRevision, BundleID: in.BundleID, TargetInstanceID: in.TargetInstanceID, StageRoot: in.StageRoot}, nil
}
func perform(ctx context.Context, args []string) (report, error) {
	out := report{State: "unconfirmed"}
	if len(args) == 0 {
		return out, migration.ErrSourceBusiness
	}
	command := args[0]
	if command != "plan" && command != "stage" && command != "verify" {
		return out, migration.ErrSourceBusiness
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	file := flags.String("request", "", "explicit private approved request")
	if flags.Parse(args[1:]) != nil || flags.NArg() != 0 || *file == "" {
		return out, migration.ErrSourceBusiness
	}
	in, e := approved(*file)
	if e != nil {
		return out, e
	}
	if command == "plan" {
		p, e := migration.PlanSourceBusiness(ctx, in)
		if e != nil {
			return out, e
		}
		out.OK = true
		out.State = "planned_only"
		out.SourceSHA256 = p.SourceSHA256
		return out, nil
	}
	var r migration.SourceBusinessReceipt
	if command == "stage" {
		r, e = migration.StageSourceBusiness(ctx, in)
	} else {
		r, e = migration.VerifySourceBusiness(ctx, in)
	}
	if e != nil {
		return out, e
	}
	out.OK = true
	out.State = r.State
	out.SourceSHA256 = r.Plan.SourceSHA256
	out.TargetSHA256 = r.TargetSHA256
	out.Tables = len(r.Tables)
	out.DatabaseReferences = r.DatabaseReferences
	for _, n := range r.Tables {
		out.Rows += n
	}
	return out, nil
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	out, e := perform(ctx, os.Args[1:])
	if e != nil {
		out = report{State: "unconfirmed"}
		if errors.Is(e, context.Canceled) {
			out.State = "cancelled_evidence_retained"
		}
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
	if e != nil {
		os.Exit(1)
	}
}
