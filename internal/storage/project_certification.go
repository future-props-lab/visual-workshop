package storage

import (
	"context"
	"database/sql"
	"time"

	pc "github.com/future-props-lab/fpl-core/packages/go/apphost/projectcertification"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

// CertifyProject commits the marker and its local audit event together.
// Historical signed receipts belong to a separate protocol and remain untouched.
func (s *Projects) CertifyProject(ctx context.Context, c pc.Command) (pc.Result, error) {
	if err := c.Validate(); err != nil {
		return pc.Result{}, err
	}
	if c.Kind != "visual" {
		return pc.Result{}, fault.New(404, "not_found", "项目不存在")
	}
	var out pc.Result
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if err := c.Refresh(ctx); err != nil {
			return err
		}
		current, err := load(ctx, tx, c.OwnerID, c.ProjectID)
		if err != nil {
			return err
		}
		prior, found, err := pc.Existing(ctx, tx, c)
		if err != nil {
			return err
		}
		if found {
			// An old success cannot describe a subsequently edited project.
			if current.Revision != prior.Revision || current.Official != prior.IsOfficial {
				return fault.Revision(c.ExpectedRevision, current.Revision, current)
			}
			out = prior
			return nil
		}
		if current.Revision != c.ExpectedRevision {
			return fault.Revision(c.ExpectedRevision, current.Revision, current)
		}
		changed, err := tx.ExecContext(ctx, `UPDATE visual_workshop_projects SET is_official=?, revision=revision+1, updated_at=? WHERE owner_user_id=? AND id=? AND revision=?`,
			c.IsOfficial, stamp(), c.OwnerID, c.ProjectID, c.ExpectedRevision)
		if err != nil {
			return err
		}
		count, err := changed.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return fault.New(409, "revision_conflict", "项目认证状态未能更新")
		}
		if err := c.Refresh(ctx); err != nil {
			return err
		}
		out = pc.Result{ID: current.ID, IsOfficial: c.IsOfficial, Revision: current.Revision + 1}
		return pc.Record(ctx, tx, c, current.Official, out, time.Now().UTC())
	})
	if err != nil {
		return pc.Result{}, err
	}
	return out, nil
}
