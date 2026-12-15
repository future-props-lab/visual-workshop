// Package accountmigration registers the application's stopped storage adapter.
package accountmigration

import (
	"github.com/future-props-lab/fpl-core/packages/go/accountmerge"
	"github.com/future-props-lab/visual-workshop/internal/schema"
)

func Provider() accountmerge.Provider {
	return accountmerge.Provider{App: "dsh-visual-workshop", Service: "visual", Projects: "visual_workshop_projects", Port: 9361, Open: schema.Open, UpgradeBusiness: schema.Upgrade, Restricted: []string{}}
}
