package schema

import (
	"context"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
)

// Upgrade is explicit stopped maintenance of existing, registered business stores.
// It never creates missing databases or adopts an unowned legacy installation.
func Upgrade(ctx context.Context, root string) error {
	return apphost.UpgradeBusiness(ctx, root, "dsh-visual-workshop", Registries())
}
