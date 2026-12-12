package storage

import (
	"database/sql"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/sourceassets"
)

// NewSourceOriginalBindings keeps the exact v1 keys and UTC microsecond
// timestamps of Visual's existing receipts. Runtime and offline paths must
// select the same application, service and namespace.
func NewSourceOriginalBindings(db *sql.DB) sourceassets.SourceOriginalBindings {
	return sourceassets.SourceOriginalBindings{
		DB: db, Application: "dsh-visual-workshop", Service: "visual",
		Format: sourceassets.ReceiptFormat{
			Kind:            "visual-source-original-binding-v1",
			CreatedAtLayout: "2006-01-02T15:04:05.000000Z",
		},
	}
}
