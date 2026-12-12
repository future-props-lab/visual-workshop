package migration

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"

	coreoriginals "github.com/future-props-lab/fpl-core/maintenance/originals"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/sourceassets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/visual-workshop/internal/schema"
	"github.com/future-props-lab/visual-workshop/internal/storage"
)

type originalAssemblyPlan struct {
	Version                                                                              int
	Application, Instance, OwnerID, ManifestSHA256, BusinessSHA256, SourceBusinessSHA256 string
	AssetIDs                                                                             []string
	UnavailableHistory                                                                   []BusinessSelector
}
type OriginalAssemblyResult struct {
	Expected, Imported, Existing, Projected int    `json:",omitempty"`
	State                                   string `json:"state"`
	PlanSHA256                              string `json:"plan_sha256"`
	UnavailableAssets                       int    `json:"unavailable_historical_assets,omitempty"`
}

const originalAssemblyPlanName = "visual-source-originals-plan.json"

func originalItem(e coreoriginals.Evidence) sourceassets.SourceOriginalImportItem {
	a, p := e.Asset(), e.Provenance()
	projection := a
	projection.StorageVersion = assets.ImportedStorageVersion
	projection.StorageKey = "source-" + p.SourceFingerprint
	projection.Kind, projection.MIMEType = p.Kind, p.MIME
	// Foreign provider placement stays in the complete original snapshot. Only
	// Visual's project selector is projected here; original folder organization
	// remains in that receipt until the owning folder import is settled.
	projection.GalgameProjectID, projection.VideoProjectID, projection.MotionProjectID, projection.FolderID = sql.NullString{}, sql.NullString{}, sql.NullString{}, sql.NullString{}
	binding := sourceassets.Binding{Schema: 1, Owner: a.OwnerID, AssetID: a.ID, Application: sourceBusinessProvider, Locator: projection.StorageKey, Filename: a.OriginalFilename, Kind: p.Kind, MIME: p.MIME, SHA256: p.ContentSHA256, SourceFingerprint: p.SourceFingerprint, ByteSize: a.ByteSize}
	return sourceassets.SourceOriginalImportItem{SourceRow: e.SourceRow(), SourceAssetRowSHA256: p.SourceAssetRowSHA256, SourcePlanSHA256: p.PlanSHA256, Original: sourceassets.SnapshotSourceOriginal(a), Projection: sourceassets.SnapshotSourceOriginal(projection), Binding: binding}
}

// AssembleSourceOriginals publishes provider-owned projection receipts only.
// Full account/application publication and folder/pin/history restoration stay
// separate. A failed/partial run remains paused and can reconcile exact receipts.
func AssembleSourceOriginals(ctx context.Context, r SourceBusinessRequest, root string, core *coreoriginals.Store, inventory coreoriginals.Inventory) (result OriginalAssemblyResult, resultErr error) {
	phase := "original_business_verification"
	defer func() {
		var existing *SourceBusinessFailure
		if resultErr != nil && !errors.As(resultErr, &existing) {
			resultErr = &SourceBusinessFailure{phase, resultErr}
		}
	}()
	if core == nil {
		return result, ErrSourceBusiness
	}
	if err := inventory.Check(ctx); err != nil {
		return result, err
	}
	preserved, err := VerifySourceBusiness(ctx, r)
	if err != nil {
		return result, err
	}
	err = apphost.WithPausedInstallation(ctx, root, sourceBusinessProvider, func(bound apphost.PausedInstallation) error {
		phase = "original_application_binding"
		if bound.AccountID != inventory.OwnerID() {
			return ErrSourceBusiness
		}
		raw, err := privatefile.Read(filepath.Join(root, businessAssemblyRecord), 16<<10)
		if err != nil {
			return err
		}
		var assembled BusinessAssemblyReceipt
		if decode(raw, &assembled) != nil || assembled.State != "business_staged" || assembled.Instance != bound.Instance || assembled.AccountID != bound.AccountID || assembled.TargetSHA256 != preserved.TargetSHA256 || assembled.SourceSHA256 != r.Database.SHA256 || assembled.ManifestSHA256 != r.BundleID {
			return ErrSourceBusiness
		}
		business, err := fileHash(ctx, filepath.Join(root, "visual", "service.db"))
		if err != nil || business.SHA256 != assembled.TargetSHA256 {
			return ErrSourceBusiness
		}
		selected := map[string]bool{}
		phase = "original_reference_selection"
		references := map[BusinessSelector]bool{}
		coverage, err := selectSourceBusiness(ctx, r, bound.AccountID, func(s BusinessSelector) error {
			if s.AssetID != "" {
				selected[s.AssetID] = true
				references[s] = true
			}
			return nil
		})
		if err != nil || !coverage.ReferenceComplete {
			return ErrSourceBusiness
		}
		available := map[string]bool{}
		phase = "original_custody_inventory"
		if err = core.VisitMetadata(ctx, bound.AccountID, func(a assets.Asset) error {
			available[a.ID] = true
			if a.ProjectID.Valid {
				selected[a.ID] = true
			}
			return nil
		}); err != nil {
			return err
		}
		ids := []string{}
		phase = "original_history_absence"
		unavailable := []BusinessSelector{}
		absent := map[string]bool{}
		for id := range selected {
			if !available[id] {
				if err := inventory.AssertAbsent(ctx, id); err != nil {
					return err
				}
				absent[id] = true
				continue
			}
			ids = append(ids, id)
		}
		for ref := range references {
			if absent[ref.AssetID] {
				unavailable = append(unavailable, ref)
			}
		}
		if err := verifyUnavailableHistory(ctx, r, bound.AccountID, unavailable); err != nil {
			return err
		}
		sort.Slice(unavailable, func(i, j int) bool {
			a, b := unavailable[i], unavailable[j]
			if a.AssetID != b.AssetID {
				return a.AssetID < b.AssetID
			}
			if a.ProjectID != b.ProjectID {
				return a.ProjectID < b.ProjectID
			}
			if a.Table != b.Table {
				return a.Table < b.Table
			}
			return a.Field < b.Field
		})
		sort.Strings(ids)
		plan := originalAssemblyPlan{Version: 1, Application: sourceBusinessProvider, Instance: bound.Instance, OwnerID: bound.AccountID, ManifestSHA256: r.BundleID, BusinessSHA256: assembled.TargetSHA256, SourceBusinessSHA256: r.Database.SHA256, AssetIDs: ids, UnavailableHistory: unavailable}
		planRaw, err := json.Marshal(plan)
		phase = "original_import_plan"
		if err != nil {
			return err
		}
		sum := sha256.Sum256(planRaw)
		planSHA := hex.EncodeToString(sum[:])
		planPath := filepath.Join(root, originalAssemblyPlanName)
		if prior, err := privatefile.Read(planPath, 64<<20); err == nil {
			var old originalAssemblyPlan
			if decode(prior, &old) != nil || !reflect.DeepEqual(old, plan) {
				return ErrSourceBusiness
			}
		} else if os.IsNotExist(err) {
			if err = privatefile.JSON(planPath, plan); err != nil {
				return err
			}
		} else {
			return err
		}
		origin := sourceassets.SourceOriginalImportOrigin{ManifestSHA256: r.BundleID, ProviderReceiptSHA256: planSHA, TargetInstance: bound.Instance}
		check := func(ctx context.Context, o sourceassets.SourceOriginalImportOrigin) error {
			if o != origin {
				return ErrSourceBusiness
			}
			if err := bound.Check(ctx); err != nil {
				return err
			}
			if err := inventory.Check(ctx); err != nil {
				return err
			}
			current, err := privatefile.Read(planPath, 64<<20)
			if err != nil {
				return err
			}
			var p originalAssemblyPlan
			if decode(current, &p) != nil || !reflect.DeepEqual(p, plan) {
				return ErrSourceBusiness
			}
			return nil
		}
		db, err := schema.Open(ctx, root, "assets")
		if err != nil {
			return err
		}
		defer db.Close()
		store := storage.NewSourceOriginalBindings(db)
		result.Expected = len(ids)
		result.UnavailableAssets = len(absent)
		result.PlanSHA256 = planSHA
		result.State = "preparing"
		for _, id := range ids {
			phase = fmt.Sprintf("original_validation_%d", result.Projected+1)
			if err = check(ctx, origin); err != nil {
				return err
			}
			applied, applyErr := assembleOriginal(ctx, core, store, origin, bound.AccountID, id, check)
			result.Imported += applied.Imported
			result.Existing += applied.Existing
			if applyErr != nil {
				return applyErr
			}
			result.Projected++
			// Private counts are durable progress, never an activation receipt.
			if result.Projected%64 == 0 {
				if err = privatefile.JSON(filepath.Join(root, "visual-source-originals-progress.json"), result); err != nil {
					return err
				}
			}
		}
		if err = check(ctx, origin); err != nil {
			return err
		}
		result.State = "originals_staged"
		return privatefile.JSON(filepath.Join(root, "visual-source-originals-progress.json"), result)
	})
	return result, err
}

// Absence from a complete source asset inventory is allowed only in known
// inactive receipt/history slots. Current canvas/tasks/outputs still require
// real originals. Old pending reference/snapshot operations cannot be replayed.
func verifyUnavailableHistory(ctx context.Context, r SourceBusinessRequest, owner string, refs []BusinessSelector) error {
	if len(refs) == 0 {
		return nil
	}
	needMutations, needSnapshots := false, false
	for _, s := range refs {
		if s.OwnerID != owner {
			return ErrSourceBusiness
		}
		switch s.Table + "." + s.Field {
		case "project_operation_receipts.result":
		case "visual_canvas_reference_mutations.change":
			needMutations = true
		case "visual_snapshot_import_batches.result":
			needSnapshots = true
		default:
			return &SourceBusinessFailure{"current_original_reference_unavailable", ErrSourceBusiness}
		}
	}
	db, err := openCheckedDB(ctx, filepath.Join(r.StageRoot, "source.db"), true)
	if err != nil {
		return err
	}
	defer db.Close()
	for _, q := range []struct {
		needed bool
		sql    string
	}{{needMutations, `SELECT count(*) FROM visual_canvas_reference_mutations WHERE owner_user_id=? AND state!='delivered'`}, {needSnapshots, `SELECT count(*) FROM visual_snapshot_import_batches WHERE owner_user_id=? AND state NOT IN ('published','discarded')`}} {
		if !q.needed {
			continue
		}
		var n int
		if db.QueryRowContext(ctx, q.sql, owner).Scan(&n) != nil || n != 0 {
			return &SourceBusinessFailure{"pending_original_reference_unavailable", ErrSourceBusiness}
		}
	}
	return nil
}

// One original is committed through the same evidence/receipt protocol for
// primary/history restoration and later owned organization additions.
func assembleOriginal(ctx context.Context, core *coreoriginals.Store, store sourceassets.SourceOriginalBindings, origin sourceassets.SourceOriginalImportOrigin, owner, id string, check func(context.Context, sourceassets.SourceOriginalImportOrigin) error) (result sourceassets.SourceOriginalImportResult, resultErr error) {
	err := core.WithOriginal(ctx, owner, id, func(e coreoriginals.Evidence) error {
		expected := originalItem(e)
		if expected.Original.OwnerID != owner || e.Provenance().ManifestSHA256 != origin.ManifestSHA256 {
			return ErrSourceBusiness
		}
		var err error
		result, err = store.ImportSourceOriginals(ctx, sourceassets.SourceOriginalImport{Origin: origin, Items: []sourceassets.SourceOriginalImportItem{expected}}, sourceassets.SourceOriginalImportChecks{CheckStaging: check, VerifySource: func(ctx context.Context, o sourceassets.SourceOriginalImportOrigin, item sourceassets.SourceOriginalImportItem) error {
			if o != origin || !reflect.DeepEqual(item, expected) {
				return ErrSourceBusiness
			}
			return e.Check(ctx)
		}})
		return err
	})
	if err != nil {
		return result, err
	}
	err = core.Project(ctx, owner, sourceBusinessProvider, id, origin.ProviderReceiptSHA256, func(ctx context.Context, p coreoriginals.Projection) error {
		if p.AssetID != id || p.Owner != owner {
			return ErrSourceBusiness
		}
		if err := check(ctx, origin); err != nil {
			return err
		}
		return store.VerifyImportedOriginal(ctx, origin, p)
	})
	return result, err
}
