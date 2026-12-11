package storage

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
)

// StopChecks reads this provider's declared ledgers. A local shutdown cannot
// turn an unsettled handoff or unknown remote job into a terminal result.
type StopChecks struct {
	Business, Files, Rendering *sql.DB
	References                 interface{ ResumePending(context.Context) error }
}

func (c StopChecks) Blockers(ctx context.Context) ([]protocol.LifecycleBlocker, error) {
	if c.References == nil {
		return nil, fmt.Errorf("引用回执端口未连接")
	}
	if err := c.References.ResumePending(ctx); err != nil {
		return nil, err
	}
	return apphost.LifecycleBlockers(ctx, []apphost.LedgerCheck{
		{DB: c.Business, Table: "visual_canvas_reference_mutations", Column: "state", Terminal: []string{"delivered", "aborted"}},
		{DB: c.Business, Table: "visual_native_project_removals", Column: "state", Terminal: []string{"done"}},
		{DB: c.Business, Table: "visual_generation_tasks", Column: "status", Terminal: []string{"completed", "failed", "cancelled"}},
		{DB: c.Business, Table: "visual_generation_batches", Column: "status", Terminal: []string{"completed", "failed", "cancelled"}},
		{DB: c.Business, Table: "visual_acceptance_runs", Column: "status", Terminal: []string{"completed", "failed", "cancelled"}},
		{DB: c.Business, Table: "visual_generation_decisions", Column: "state", Terminal: []string{"active", "aborted"}},
		{DB: c.Business, Table: "visual_segment_handoffs", Column: "state", Terminal: []string{"published", "aborted"}},
		{DB: c.Business, Table: "visual_snapshot_import_batches", Column: "state", Terminal: []string{"published", "discarded"}},
		{DB: c.Files, Table: "asset_visual_upload_stages", Column: "state", Terminal: []string{"published", "aborted"}},
		{DB: c.Files, Table: "asset_visual_archive_batches", Column: "state", Terminal: []string{"published", "aborted"}},
		{DB: c.Files, Table: "asset_reference_intents", Column: "state", Terminal: []string{"committed", "aborted"}},
		{DB: c.Files, Table: "asset_file_deletions", Column: "status", Terminal: []string{"completed", "failed"}},
		{DB: c.Rendering, Table: "motion_render_jobs", Column: "status", Terminal: []string{"completed", "succeeded", "failed", "cancelled"}},
		{DB: c.Rendering, Table: "video_media_jobs", Column: "status", Terminal: []string{"completed", "succeeded", "failed", "cancelled"}},
		{DB: c.Rendering, Table: "video_export_jobs", Column: "status", Terminal: []string{"completed", "succeeded", "failed", "cancelled"}},
		{DB: c.Rendering, Table: "galgame_export_jobs", Column: "status", Terminal: []string{"completed", "succeeded", "failed", "cancelled"}},
	})
}
