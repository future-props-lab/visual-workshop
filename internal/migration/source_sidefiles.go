package migration

import (
	"context"
	"path/filepath"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/sourcebusiness"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
)

// PreserveSourceSidefiles keeps Visual's non-DB source facts in its own inert
// archive. It does not replay a project-copy operation or open an old service.
func PreserveSourceSidefiles(ctx context.Context, r SourceBusinessRequest, root string) (result sourcebusiness.TreeArchiveReceipt, resultErr error) {
	if _, err := PlanSourceBusiness(ctx, r); err != nil {
		return result, err
	}
	err := apphost.WithPausedInstallation(ctx, root, sourceBusinessProvider, func(bound apphost.PausedInstallation) error {
		raw, err := privatefile.Read(filepath.Join(root, businessAssemblyRecord), 16<<10)
		if err != nil {
			return err
		}
		var assembled BusinessAssemblyReceipt
		if decode(raw, &assembled) != nil || assembled.State != "business_staged" || assembled.Instance != bound.Instance || assembled.AccountID != bound.AccountID || assembled.SourceSHA256 != r.Database.SHA256 || assembled.ManifestSHA256 != r.BundleID {
			return ErrSourceBusiness
		}
		contract := sourcebusiness.TreeContract{Provider: sourceBusinessProvider + "-sidefiles", SourceRevision: r.SourceRevision, RootRelative: filepath.ToSlash(filepath.Dir(SourceBusinessPath)), Exclude: []string{"service.db", ".service.lock"}, MaximumFiles: 100_000, MaximumBytes: 32 << 30, MaximumFileBytes: 16 << 30}
		result, err = sourcebusiness.PreserveTree(ctx, contract, sourcebusiness.TreeRequest{SnapshotRoot: r.SnapshotRoot, Manifest: sourcebusiness.FileEvidence{Path: r.Manifest.Path, Bytes: r.Manifest.Bytes, SHA256: r.Manifest.SHA256}, Destination: filepath.Join(root, "source-sidefiles")})
		if err != nil {
			return err
		}
		return bound.Check(ctx)
	})
	return result, err
}
