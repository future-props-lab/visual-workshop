package schema

import (
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

// The frozen Source prefix stays untouched. Common dispatch and native private
// planning evidence join the SAME owning Visual DB and migration ledger.
func generationIntakeMigrations() []sqlite.Migration {
	out := dispatch.Migrations()
	return append(out, sqlite.Migration{ID: "0027_go_generation_intakes", SQL: `
CREATE TABLE visual_native_generation_intakes (
    id TEXT PRIMARY KEY NOT NULL REFERENCES visual_generation_decisions(id) ON DELETE CASCADE,
    owner_user_id TEXT NOT NULL,
    project_id TEXT NOT NULL,
    request_id TEXT NOT NULL,
    input_sha256 TEXT NOT NULL,
    plan_sha256 TEXT NOT NULL,
    plan_json TEXT NOT NULL,
    actor_json TEXT NOT NULL,
    batch_json TEXT NOT NULL,
    version INTEGER NOT NULL CHECK(version=1),
    UNIQUE(owner_user_id,request_id)
);
CREATE INDEX ix_visual_native_generation_intakes_project
    ON visual_native_generation_intakes(owner_user_id,project_id);
`})
}
