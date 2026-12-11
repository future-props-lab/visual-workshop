package migration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
)

// SourceBusinessSelection is private, provider-owned retention evidence. It
// does not authorize original reads, account activation or job execution.
type SourceBusinessSelection struct {
	Version          int                       `json:"version"`
	Provider         string                    `json:"provider"`
	BundleID         string                    `json:"bundle_id"`
	TargetInstanceID string                    `json:"target_instance_id"`
	SourceSHA256     string                    `json:"source_sha256"`
	BusinessSHA256   string                    `json:"business_sha256"`
	OwnerID          string                    `json:"owner_id"`
	Coverage         BusinessSelectionCoverage `json:"coverage"`
	Selectors        []BusinessSelector        `json:"selectors"`
	Occurrences      int64                     `json:"reference_occurrences"`
}

type SourceBusinessSelectionReceipt struct {
	SHA256      string                    `json:"sha256"`
	Bytes       int64                     `json:"bytes"`
	Selectors   int                       `json:"selectors"`
	Coverage    BusinessSelectionCoverage `json:"coverage"`
	Occurrences int64                     `json:"reference_occurrences"`
}

// ExportSourceBusinessSelection publishes only after the full owning-provider
// selection succeeds. A failed walk leaves no partial authority-looking file.
// Existing output is verified byte for byte; it is never overwritten/adopted.
func ExportSourceBusinessSelection(ctx context.Context, r SourceBusinessRequest, owner, output string) (_ SourceBusinessSelectionReceipt, resultErr error) {
	phase := "selection_output_binding"
	defer func() {
		var existing *SourceBusinessFailure
		if resultErr != nil && !errors.As(resultErr, &existing) {
			resultErr = &SourceBusinessFailure{phase, resultErr}
		}
	}()
	var result SourceBusinessSelectionReceipt
	if !filepath.IsAbs(output) || filepath.Clean(output) != output || inside(r.StageRoot, output) || inside(r.SnapshotRoot, output) {
		return result, ErrSourceBusiness
	}
	if _, err := privatefile.CheckRoot(filepath.Dir(output)); err != nil {
		return result, ErrSourceBusiness
	}
	preserved, err := VerifySourceBusiness(ctx, r)
	if err != nil {
		return result, err
	}
	selection := SourceBusinessSelection{Version: 1, Provider: sourceBusinessProvider, BundleID: r.BundleID, TargetInstanceID: r.TargetInstanceID, SourceSHA256: r.Database.SHA256, BusinessSHA256: preserved.TargetSHA256, OwnerID: owner, Selectors: []BusinessSelector{}}
	phase = "selection_walk"
	seen := map[BusinessSelector]bool{}
	selection.Coverage, err = selectSourceBusiness(ctx, r, owner, func(s BusinessSelector) error {
		selection.Occurrences++
		if selection.Occurrences > 50_000_000 {
			return ErrSourceBusiness
		}
		// Large histories repeat the same source asset slot millions of times.
		// Full occurrence evidence stays in the preserved DB/reference proof;
		// the coordinator needs each distinct owner/project/table/field locator.
		if seen[s] {
			return nil
		}
		if len(selection.Selectors) >= 1_000_000 {
			return ErrSourceBusiness
		}
		seen[s] = true
		selection.Selectors = append(selection.Selectors, s)
		return nil
	})
	if err != nil {
		return result, err
	}
	if !selection.Coverage.ReferenceComplete {
		return result, ErrSourceBusiness
	}
	sort.Slice(selection.Selectors, func(i, j int) bool {
		a, b := selection.Selectors[i], selection.Selectors[j]
		if a.ProjectID != b.ProjectID {
			return a.ProjectID < b.ProjectID
		}
		if a.Table != b.Table {
			return a.Table < b.Table
		}
		if a.Field != b.Field {
			return a.Field < b.Field
		}
		return a.AssetID < b.AssetID
	})
	phase = "selection_encoding"
	raw, err := json.Marshal(selection)
	if err != nil || len(raw) > 256<<20 {
		return result, ErrSourceBusiness
	}
	raw = append(raw, '\n')
	// Exclusive publish, anchored to an existing owner-only parent. A concurrent
	// different export can never replace the coordinator's prior evidence.
	phase = "selection_publication"
	d, err := privatefile.OpenDirectory(filepath.Dir(filepath.Dir(output)), filepath.Base(filepath.Dir(output)), false)
	if err != nil {
		return result, ErrSourceBusiness
	}
	defer d.Close()
	_, err = d.Replace(ctx, filepath.Base(output), bytes.NewReader(raw), 256<<20, func(f *os.File) error {
		if f == nil {
			return nil
		}
		old := make([]byte, len(raw)+1)
		n, e := f.ReadAt(old, 0)
		if e != nil && n != len(raw) {
			return ErrSourceBusiness
		}
		if n != len(raw) || !bytes.Equal(old[:n], raw) {
			return ErrSourceBusiness
		}
		return nil
	})
	if err != nil {
		return result, ErrSourceBusiness
	}
	sum := sha256.Sum256(raw)
	return SourceBusinessSelectionReceipt{SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(raw)), Selectors: len(selection.Selectors), Coverage: selection.Coverage, Occurrences: selection.Occurrences}, nil
}
