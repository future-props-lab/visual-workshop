package migration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/sourcebusiness"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/visual-workshop/internal/storage"
)

// ActivateSourceVisualPublication verifies this provider's completed baseline
// under its lifecycle lock. Core independently confirms the same publication
// through its public installation API before releasing this target's pause.
func ActivateSourceVisualPublication(ctx context.Context, root, expectedSHA string) error {
	return apphost.ActivateSourceVisual(ctx, root, expectedSHA, func(ctx context.Context, bound apphost.PausedInstallation) error {
		raw, err := privatefile.Read(filepath.Join(root, visualPublicationName), 64<<20)
		if err != nil {
			return err
		}
		h := sha256.Sum256(raw)
		var p VisualPublication
		if hex.EncodeToString(h[:]) != expectedSHA || decode(raw, &p) != nil || p.Version != 1 || p.State != "verified_stopped" || p.Instance != bound.Instance || p.AccountID != bound.AccountID || p.Application != bound.ApplicationID || p.CoreOrigin != bound.CoreOrigin || p.ApplicationOrigin != bound.ApplicationOrigin {
			return ErrSourceBusiness
		}
		actual, err := fileHash(ctx, filepath.Join(root, "visual/service.db"))
		if err != nil || actual.SHA256 != p.BusinessSHA256 {
			return ErrSourceBusiness
		}
		raw, err = privatefile.Read(filepath.Join(root, organizationPlanName), 64<<20)
		var organization organizationAssemblyPlan
		if err != nil || decode(raw, &organization) != nil {
			return ErrSourceBusiness
		}
		// The canonical organization plan uses the same hash as its stopped
		// acknowledgement, and its complete provider projection is re-read.
		if err = verifyActivationOrganization(ctx, root, organization, p); err != nil {
			return err
		}
		if actual, err := sourcebusiness.VerifyTree(ctx, filepath.Join(root, "source-sidefiles"), p.Sidefiles.PlanSHA256); err != nil || actual != p.Sidefiles {
			return ErrSourceBusiness
		}
		return bound.Check(ctx)
	})
}

func verifyActivationOrganization(ctx context.Context, root string, organization organizationAssemblyPlan, p VisualPublication) error {
	raw, err := json.Marshal(organization)
	h := sha256.Sum256(raw)
	if err != nil || hex.EncodeToString(h[:]) != p.OrganizationPlanSHA256 || organization.Instance != p.Instance || organization.OwnerID != p.AccountID || organization.ManifestSHA256 != p.Source.ManifestSHA256 || organization.BusinessSHA256 != p.BusinessSHA256 || len(organization.AssetIDs) != len(p.Originals) {
		return ErrSourceBusiness
	}
	db, err := openCheckedDB(ctx, filepath.Join(root, "assets/service.db"), true)
	if err != nil {
		return err
	}
	defer db.Close()
	store := storage.SourceOriginalBindings{DB: db}
	if err = store.VerifySourceOrganization(ctx, p.AccountID, organization.Facts, organization.AssetIDs); err != nil {
		return err
	}
	for _, expected := range p.Originals {
		actual, err := store.SourceOriginalPublication(ctx, p.AccountID, expected.AssetID)
		if err != nil || actual != expected {
			return ErrSourceBusiness
		}
	}
	return nil
}
