package migration

import (
	"context"
	"crypto/sha256"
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
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/schema"
	"github.com/future-props-lab/visual-workshop/internal/storage"
)

type organizationAssemblyPlan struct {
	Version                                                                                int
	Application, Instance, OwnerID, ManifestSHA256, BusinessSHA256, BaseOriginalPlanSHA256 string
	Facts                                                                                  []coreoriginals.OrganizationSnapshot
	AssetIDs, AdditionalAssetIDs                                                           []string
}
type OrganizationAssemblyResult struct {
	State                                                                   string `json:"state"`
	PlanSHA256                                                              string `json:"plan_sha256"`
	Assets                                                                  int    `json:"assets"`
	AdditionalOriginals, ExistingAdditionalOriginals, AdditionalProjections int
	Organization                                                            sourceassets.SourceOrganizationResult `json:"organization"`
}

const organizationPlanName = "visual-source-organization-plan.json"

func AssembleSourceOrganization(ctx context.Context, r SourceBusinessRequest, root string, core *coreoriginals.Store, inventory coreoriginals.Inventory) (result OrganizationAssemblyResult, resultErr error) {
	phase := "organization_source_binding"
	defer func() {
		var existing *SourceBusinessFailure
		if resultErr != nil && !errors.As(resultErr, &existing) {
			resultErr = &SourceBusinessFailure{phase, resultErr}
		}
	}()
	if core == nil {
		return result, ErrSourceBusiness
	}
	if _, err := sourcePlan(r); err != nil {
		return result, err
	}
	if err := inventory.Check(ctx); err != nil {
		return result, err
	}
	err := apphost.WithPausedInstallation(ctx, root, sourceBusinessProvider, func(bound apphost.PausedInstallation) error {
		if bound.AccountID != inventory.OwnerID() {
			return ErrSourceBusiness
		}
		raw, err := privatefile.Read(filepath.Join(root, businessAssemblyRecord), 16<<10)
		if err != nil {
			return err
		}
		var assembled BusinessAssemblyReceipt
		if decode(raw, &assembled) != nil || assembled.State != "business_staged" || assembled.AccountID != bound.AccountID || assembled.Instance != bound.Instance || assembled.ManifestSHA256 != r.BundleID || assembled.SourceSHA256 != r.Database.SHA256 {
			return ErrSourceBusiness
		}
		phase = "organization_business_verification"
		if err := settleEmptyTargetJournal(ctx, FileEvidence{filepath.Join(root, "visual/service.db"), assembled.TargetBytes, assembled.TargetSHA256}, root, bound.Check); err != nil {
			return err
		}
		actual, err := fileHash(ctx, filepath.Join(root, "visual/service.db"))
		if err != nil || actual.SHA256 != assembled.TargetSHA256 {
			return ErrSourceBusiness
		}
		phase = "organization_business_read"
		business, err := openCheckedDB(ctx, actual.Path, true)
		if err != nil {
			return err
		}
		if err := sqlite.Check(ctx, business, "visual", schema.Registries()["visual"]); err != nil {
			business.Close()
			return err
		}
		rows, err := business.QueryContext(ctx, `SELECT id,owner_user_id FROM visual_workshop_projects`)
		if err != nil {
			business.Close()
			return err
		}
		projects := map[string]string{}
		for rows.Next() {
			var id, owner string
			if err = rows.Scan(&id, &owner); err != nil {
				rows.Close()
				business.Close()
				return err
			}
			projects[id] = owner
		}
		err = rows.Err()
		rows.Close()
		business.Close()
		if err != nil {
			return err
		}
		phase = "organization_original_plan_read"
		raw, err = privatefile.Read(filepath.Join(root, originalAssemblyPlanName), 64<<20)
		if err != nil {
			return err
		}
		var base originalAssemblyPlan
		if decode(raw, &base) != nil || base.OwnerID != bound.AccountID || base.Instance != bound.Instance || base.ManifestSHA256 != r.BundleID || base.BusinessSHA256 != assembled.TargetSHA256 {
			return ErrSourceBusiness
		}
		baseRaw, _ := json.Marshal(base)
		baseSum := sha256.Sum256(baseRaw)
		phase = "organization_inventory"
		originals := map[string]assets.Asset{}
		if err = core.VisitMetadata(ctx, bound.AccountID, func(a assets.Asset) error { originals[a.ID] = a; return nil }); err != nil {
			return err
		}
		evidence := map[string]coreoriginals.OrganizationEvidence{}
		all := []coreoriginals.OrganizationSnapshot{}
		if err = inventory.VisitOrganization(ctx, func(e coreoriginals.OrganizationEvidence) error {
			d := e.Snapshot()
			key := d.Table + "\x00" + d.RowSHA256
			if _, ok := evidence[key]; ok {
				return ErrSourceBusiness
			}
			evidence[key] = e
			all = append(all, d)
			return nil
		}); err != nil {
			return err
		}
		selection, err := selectOrganization(bound.AccountID, projects, originals, base.AssetIDs, all)
		if err != nil {
			return err
		}
		baseIDs := map[string]bool{}
		for _, id := range base.AssetIDs {
			baseIDs[id] = true
		}
		extra := []string{}
		for _, id := range selection.AssetIDs {
			if !baseIDs[id] {
				extra = append(extra, id)
			}
		}
		sort.Strings(extra)
		plan := organizationAssemblyPlan{Version: 1, Application: sourceBusinessProvider, Instance: bound.Instance, OwnerID: bound.AccountID, ManifestSHA256: r.BundleID, BusinessSHA256: assembled.TargetSHA256, BaseOriginalPlanSHA256: hex.EncodeToString(baseSum[:]), Facts: selection.Facts, AssetIDs: selection.AssetIDs, AdditionalAssetIDs: extra}
		planRaw, err := json.Marshal(plan)
		if err != nil || len(planRaw) > 64<<20 {
			return ErrSourceBusiness
		}
		planSum := sha256.Sum256(planRaw)
		planSHA := hex.EncodeToString(planSum[:])
		phase = "organization_intent"
		db, err := schema.Open(ctx, root, "assets")
		if err != nil {
			return err
		}
		defer db.Close()
		planPath := filepath.Join(root, organizationPlanName)
		if old, err := privatefile.Read(planPath, 64<<20); err == nil {
			var existing organizationAssemblyPlan
			if decode(old, &existing) != nil || !reflect.DeepEqual(existing, plan) {
				return ErrSourceBusiness
			}
		} else if os.IsNotExist(err) {
			// A new intent cannot adopt existing private organization, even if IDs
			// happen to coincide. Only this exact persisted intent enables retry.
			for _, table := range []string{"visual_asset_folders", "asset_visual_project_links", "asset_reference_sets", "asset_reference_pins"} {
				var count int
				if db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count) != nil || count != 0 {
					return ErrSourceBusiness
				}
			}
			if err = bound.Check(ctx); err != nil {
				return err
			}
			if err = privatefile.JSON(planPath, plan); err != nil {
				return err
			}
		} else {
			return err
		}
		diskPlan, err := fileHash(ctx, planPath)
		if err != nil {
			return err
		}
		held, err := openSource(diskPlan, false)
		if err != nil {
			return err
		}
		defer held.f.Close()
		check := func(ctx context.Context) error {
			if err := bound.Check(ctx); err != nil {
				return err
			}
			if err := inventory.Check(ctx); err != nil {
				return err
			}
			return held.check()
		}
		store := storage.NewSourceOriginalBindings(db)
		for _, id := range base.AssetIDs {
			if _, err = store.LookupSourceOriginal(ctx, bound.AccountID, id); err != nil {
				return err
			}
		}
		origin := sourceassets.SourceOriginalImportOrigin{ManifestSHA256: r.BundleID, ProviderReceiptSHA256: planSHA, TargetInstance: bound.Instance}
		checkOriginal := func(ctx context.Context, o sourceassets.SourceOriginalImportOrigin) error {
			if o != origin {
				return ErrSourceBusiness
			}
			return check(ctx)
		}
		result.State = "preparing"
		result.PlanSHA256 = planSHA
		result.Assets = len(plan.AssetIDs)
		for i, id := range extra {
			phase = fmt.Sprintf("organization_original_%d", i+1)
			applied, err := assembleOriginal(ctx, core, store, origin, bound.AccountID, id, checkOriginal)
			result.AdditionalOriginals += applied.Imported
			result.ExistingAdditionalOriginals += applied.Existing
			if err != nil {
				return err
			}
			result.AdditionalProjections++
		}
		phase = "organization_projection"
		selectedEvidence := []coreoriginals.OrganizationEvidence{}
		expected := map[string]coreoriginals.OrganizationSnapshot{}
		for _, d := range plan.Facts {
			key := d.Table + "\x00" + d.RowSHA256
			e, ok := evidence[key]
			if !ok {
				return ErrSourceBusiness
			}
			selectedEvidence = append(selectedEvidence, e)
			expected[key] = d
		}
		result.Organization, err = store.ImportSourceOrganization(ctx, bound.AccountID, selectedEvidence, plan.AssetIDs, sourceassets.SourceOrganizationChecks{CheckStaging: check, VerifyScope: func(ctx context.Context, d coreoriginals.OrganizationSnapshot) error {
			value, ok := expected[d.Table+"\x00"+d.RowSHA256]
			if !ok || !reflect.DeepEqual(value, d) || d.ManifestSHA256 != r.BundleID {
				return ErrSourceBusiness
			}
			return check(ctx)
		}})
		if err != nil {
			return err
		}
		if err = check(ctx); err != nil {
			return err
		}
		result.State = "organization_staged"
		return privatefile.JSON(filepath.Join(root, "visual-source-organization-receipt.json"), result)
	})
	return result, err
}
