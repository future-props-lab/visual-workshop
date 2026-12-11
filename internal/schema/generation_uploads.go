package schema

import "github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"

// Native additions never edit the frozen Source prefix. Serve checks these;
// only explicit init or stopped upgrade can apply them.
func generationUploadMigrations() []sqlite.Migration {
	return []sqlite.Migration{{ID: "0026_go_generation_uploads", SQL: `
CREATE TABLE visual_native_generation_uploads (
    id TEXT PRIMARY KEY NOT NULL,
    owner_user_id TEXT NOT NULL,
    input_sha256 TEXT NOT NULL,
    sequence INTEGER NOT NULL CHECK(sequence >= 0),
    value TEXT NOT NULL
);
CREATE INDEX ix_visual_native_generation_uploads_owner
    ON visual_native_generation_uploads(owner_user_id);
`}}
}
