package schema

import "github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"

func projectRemovalMigrations() []sqlite.Migration {
	return []sqlite.Migration{{ID: "0030_go_project_removals", SQL: `
CREATE TABLE visual_native_project_removals (
 owner_user_id TEXT NOT NULL,
 project_id TEXT NOT NULL,
 confirmation TEXT NOT NULL,
 expected_revision INTEGER NOT NULL,
 canvas_revision INTEGER NOT NULL,
 reference_request TEXT NOT NULL,
 retained_assets TEXT NOT NULL,
 choice_sha256 TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('committed','done')),
 PRIMARY KEY(owner_user_id,project_id)
);
`}}
}
