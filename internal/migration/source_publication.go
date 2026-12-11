package migration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/sourcebusiness"
	coreoriginals "github.com/future-props-lab/fpl-core/maintenance/originals"
	corepublication "github.com/future-props-lab/fpl-core/maintenance/publication"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/schema"
	"github.com/future-props-lab/visual-workshop/internal/storage"
)

// VisualPublication is a private stopped-provider acknowledgement, not account
// activation. The Core coordinator must independently verify its own identity,
// configuration, custody, archive and lifecycle bindings before publication.
type VisualPublication = corepublication.Provider

type VisualPublicationResult struct {
	State                                             string `json:"state"`
	SHA256                                            string `json:"sha256"`
	Originals, Projects, GenerationTasks, NodeOutputs int
}

const visualPublicationName = "visual-source-publication.json"

func VerifySourceVisualPublication(ctx context.Context, r SourceBusinessRequest, root string, core *coreoriginals.Store, inventory coreoriginals.Inventory) (result VisualPublicationResult, resultErr error) {
	phase := "publication_source_binding"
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
	source := inventory.Source()
	if source.ManifestSHA256 != r.BundleID || source.Revision != r.SourceRevision {
		return result, ErrSourceBusiness
	}
	err := apphost.WithPausedInstallation(ctx, root, sourceBusinessProvider, func(bound apphost.PausedInstallation) error {
		if bound.AccountID != inventory.OwnerID() {
			return ErrSourceBusiness
		}
		var assembled BusinessAssemblyReceipt
		raw, err := privatefile.Read(filepath.Join(root, businessAssemblyRecord), 16<<10)
		if err != nil || decode(raw, &assembled) != nil || assembled.State != "business_staged" || assembled.Instance != bound.Instance || assembled.AccountID != bound.AccountID || assembled.ManifestSHA256 != r.BundleID {
			return ErrSourceBusiness
		}
		phase = "publication_business"
		database := FileEvidence{filepath.Join(root, "visual/service.db"), assembled.TargetBytes, assembled.TargetSHA256}
		if err = settleEmptyTargetJournal(ctx, database, root, bound.Check); err != nil {
			return err
		}
		actual, err := fileHash(ctx, database.Path)
		if err != nil || actual != database {
			return ErrSourceBusiness
		}
		business, err := openCheckedDB(ctx, database.Path, true)
		if err != nil {
			return err
		}
		defer business.Close()
		if err = sqlite.Check(ctx, business, "visual", schema.Registries()["visual"]); err != nil {
			return err
		}
		publication := VisualPublication{Version: 1, State: "verified_stopped", Application: sourceBusinessProvider, Instance: bound.Instance, AccountID: bound.AccountID, CoreOrigin: bound.CoreOrigin, ApplicationOrigin: bound.ApplicationOrigin, Source: source, BusinessSHA256: assembled.TargetSHA256, Originals: []coreoriginals.Projection{}}
		for _, entry := range []struct {
			table string
			dest  *int
		}{{"visual_workshop_projects", &publication.Projects}, {"visual_generation_tasks", &publication.GenerationTasks}, {"visual_node_outputs", &publication.NodeOutputs}} {
			if business.QueryRowContext(ctx, "SELECT count(*) FROM "+entry.table).Scan(entry.dest) != nil {
				return ErrSourceBusiness
			}
		}
		phase = "publication_organization"
		raw, err = privatefile.Read(filepath.Join(root, organizationPlanName), 64<<20)
		if err != nil {
			return err
		}
		var organization organizationAssemblyPlan
		if decode(raw, &organization) != nil || organization.Instance != bound.Instance || organization.OwnerID != bound.AccountID || organization.ManifestSHA256 != r.BundleID || organization.BusinessSHA256 != assembled.TargetSHA256 {
			return ErrSourceBusiness
		}
		canonical, err := json.Marshal(organization)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(canonical)
		organizationSHA := hex.EncodeToString(sum[:])
		raw, err = privatefile.Read(filepath.Join(root, "visual-source-organization-receipt.json"), 32<<10)
		if err != nil {
			return err
		}
		var completed OrganizationAssemblyResult
		if decode(raw, &completed) != nil || completed.State != "organization_staged" || completed.PlanSHA256 != organizationSHA || completed.Assets != len(organization.AssetIDs) {
			return ErrSourceBusiness
		}
		publication.OrganizationPlanSHA256, publication.BaseOriginalPlanSHA256 = organizationSHA, organization.BaseOriginalPlanSHA256
		publication.Organization = map[string]int{"folders": completed.Organization.Folders, "links": completed.Organization.Links, "reference_sets": completed.Organization.ReferenceSets, "reference_pins": completed.Organization.Pins, "folder_placements": completed.Organization.Placements}
		raw, err = privatefile.Read(filepath.Join(root, originalAssemblyPlanName), 64<<20)
		if err != nil {
			return err
		}
		var base originalAssemblyPlan
		if decode(raw, &base) != nil {
			return ErrSourceBusiness
		}
		baseRaw, _ := json.Marshal(base)
		baseSum := sha256.Sum256(baseRaw)
		if hex.EncodeToString(baseSum[:]) != organization.BaseOriginalPlanSHA256 {
			return ErrSourceBusiness
		}
		unavailable := map[string]bool{}
		for _, s := range base.UnavailableHistory {
			if err = inventory.AssertAbsent(ctx, s.AssetID); err != nil {
				return err
			}
			unavailable[s.AssetID] = true
		}
		publication.UnavailableHistoricalAssets = len(unavailable)
		assetsDB, err := openCheckedDB(ctx, filepath.Join(root, "assets/service.db"), true)
		if err != nil {
			return err
		}
		defer assetsDB.Close()
		store := storage.SourceOriginalBindings{DB: assetsDB}
		if err = store.VerifySourceOrganization(ctx, bound.AccountID, organization.Facts, organization.AssetIDs); err != nil {
			return err
		}
		phase = "publication_originals"
		for _, id := range organization.AssetIDs {
			p, err := store.SourceOriginalPublication(ctx, bound.AccountID, id)
			if err != nil {
				return err
			}
			if err = core.VerifyProjection(ctx, p); err != nil {
				return err
			}
			publication.Originals = append(publication.Originals, p)
		}
		phase = "publication_sidefiles"
		raw, err = privatefile.Read(filepath.Join(root, "source-sidefiles/receipt.json"), 16<<10)
		if err != nil {
			return err
		}
		if decode(raw, &publication.Sidefiles) != nil || publication.Sidefiles.ManifestSHA256 != r.BundleID || publication.Sidefiles.Provider != sourceBusinessProvider+"-sidefiles" {
			return ErrSourceBusiness
		}
		if _, err = sourcebusiness.VerifyTree(ctx, filepath.Join(root, "source-sidefiles"), publication.Sidefiles.PlanSHA256); err != nil {
			return err
		}
		phase = "publication_final_binding"
		if err = bound.Check(ctx); err != nil {
			return err
		}
		if err = inventory.Check(ctx); err != nil {
			return err
		}
		encoded, err := json.Marshal(publication)
		if err != nil || len(encoded) > 64<<20 {
			return ErrSourceBusiness
		}
		encoded = append(encoded, '\n')
		sum = sha256.Sum256(encoded)
		file := filepath.Join(root, visualPublicationName)
		if existing, e := privatefile.Read(file, 64<<20); e == nil {
			if string(existing) != string(encoded) {
				return ErrSourceBusiness
			}
		} else if !os.IsNotExist(e) {
			return e
		}
		if err = privatefile.Write(file, encoded); err != nil {
			return err
		}
		result = VisualPublicationResult{State: publication.State, SHA256: hex.EncodeToString(sum[:]), Originals: len(publication.Originals), Projects: publication.Projects, GenerationTasks: publication.GenerationTasks, NodeOutputs: publication.NodeOutputs}
		return nil
	})
	return result, err
}
