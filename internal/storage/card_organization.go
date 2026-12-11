package storage

// Explicit maintenance of an existing library. Callers must hold the stopped
// application's lifecycle lock. Old card identities and media are never deleted.
import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

type CardOrganizationChange struct {
	ID          string   `json:"id"`
	Expected    int64    `json:"expected_revision"`
	Parent      *string  `json:"parent_id"`
	ParentAsset *string  `json:"parent_asset_id"`
	Candidates  []string `json:"candidate_asset_ids"`
	Archived    bool     `json:"archived"`
	Title       string   `json:"title"`
}
type CardOrganizationPlan struct {
	Schema   int                      `json:"schema"`
	Expected map[string]int64         `json:"expected_revisions"`
	Changes  []CardOrganizationChange `json:"changes"`
	Merges   []struct {
		From   string `json:"from"`
		Into   string `json:"into"`
		Reason string `json:"reason"`
	} `json:"merges"`
}
type organizationRow struct {
	data     project.CardData
	media    map[string]any
	revision int64
	source   sql.NullString
}

func organizationRows(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, owner string) (map[string]organizationRow, error) {
	rows, e := q.QueryContext(ctx, `SELECT id,revision,project_id,data,media_projects FROM visual_asset_cards WHERE owner_user_id=?`, owner)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := map[string]organizationRow{}
	for rows.Next() {
		var id, raw, media string
		var r organizationRow
		if e = rows.Scan(&id, &r.revision, &r.source, &raw, &media); e != nil {
			return nil, e
		}
		if e = json.Unmarshal([]byte(raw), &r.data); e != nil {
			return nil, e
		}
		if e = json.Unmarshal([]byte(media), &r.media); e != nil {
			return nil, e
		}
		out[id] = r
	}
	return out, rows.Err()
}
func validateOrganization(old map[string]organizationRow, p CardOrganizationPlan) (map[string]organizationRow, error) {
	bad := func(s string) (map[string]organizationRow, error) { return nil, fmt.Errorf("card organization: %s", s) }
	if p.Schema != 1 || len(p.Changes) == 0 || len(p.Expected) != len(old) {
		return bad("complete snapshot required")
	}
	next := map[string]organizationRow{}
	for id, r := range old {
		rev, ok := p.Expected[id]
		if !ok || rev != r.revision {
			return bad("snapshot changed")
		}
		r.media = cloneOrganizationMedia(r.media)
		next[id] = r
	}
	seen := map[string]bool{}
	for _, c := range p.Changes {
		r, ok := next[c.ID]
		if !ok || seen[c.ID] || c.Expected != r.revision || r.data.Kind != "character" || r.data.Archived {
			return bad("only current active character cards may change")
		}
		seen[c.ID] = true
		if c.Title == "" || len([]rune(c.Title)) > 120 || len(c.Candidates) > 80 {
			return bad("invalid title or image count")
		}
		for _, id := range c.Candidates {
			if _, e := uuid.Parse(id); e != nil {
				return bad("invalid image id")
			}
		}
		if func() int {
			ids := append([]string{}, c.Candidates...)
			slices.Sort(ids)
			return len(slices.Compact(ids))
		}() != len(c.Candidates) {
			return bad("duplicate image")
		}
		for _, a := range r.data.CandidateAssets {
			if !slices.Contains(c.Candidates, a) {
				return bad("original image removed")
			}
		}
		if r.data.Adopted != nil && !slices.Contains(c.Candidates, *r.data.Adopted) {
			return bad("adopted image removed")
		}
		if c.Archived && (!reflect.DeepEqual(c.Parent, r.data.Parent) || !reflect.DeepEqual(c.ParentAsset, r.data.ParentAsset) || c.Title != r.data.Title) {
			return bad("archiving must preserve original identity")
		}
		r.data.Title = c.Title
		r.data.Parent = c.Parent
		r.data.ParentAsset = c.ParentAsset
		r.data.CandidateAssets = c.Candidates
		r.data.Archived = c.Archived
		next[c.ID] = r
	}
	for id, r := range next {
		if r.data.Kind != "character" || r.data.Archived {
			continue
		}
		if r.data.Parent == nil {
			if r.data.ParentAsset != nil {
				return bad("root has parent image")
			}
			continue
		}
		parent, ok := next[*r.data.Parent]
		if !ok || *r.data.Parent == id || parent.data.Archived || parent.data.Kind != "character" || parent.data.Parent != nil || parent.data.Adopted == nil || !reflect.DeepEqual(parent.data.Adopted, r.data.ParentAsset) {
			return bad("active variants must directly reference an active root and its adopted image")
		}
	}
	merged := map[string]bool{}
	for _, m := range p.Merges {
		s, ok := old[m.From]
		t, tok := next[m.Into]
		n, nok := next[m.From]
		if !ok || !tok || !nok || m.From == m.Into || merged[m.From] || s.data.Kind != "character" || s.data.Archived || !n.data.Archived || t.data.Archived || !seen[m.From] || !seen[m.Into] || m.Reason == "" {
			return bad("invalid merge")
		}
		merged[m.From] = true
		images := append([]string{}, s.data.CandidateAssets...)
		if s.data.Adopted != nil {
			images = append(images, *s.data.Adopted)
		}
		for _, a := range images {
			if !slices.Contains(t.data.CandidateAssets, a) {
				return bad("merge dropped an image")
			}
		}
	}
	for _, c := range p.Changes {
		r := old[c.ID]
		if c.Archived && !merged[c.ID] && (r.data.Adopted != nil || len(r.data.CandidateAssets) > 0 || len(r.data.CandidateTasks) > 0 || r.data.Voice != nil || r.data.Model != nil) {
			return bad("nonempty archive needs merge destination")
		}
	}
	return next, nil
}
func cloneOrganizationMedia(m map[string]any) map[string]any {
	n := map[string]any{}
	for k, v := range m {
		n[k] = v
	}
	return n
}

func (s *Projects) OrganizeCards(ctx context.Context, owner string, p CardOrganizationPlan) error {
	if s.References == nil || s.CardFiles == nil {
		return errors.New("card retention unavailable")
	}
	old, e := organizationRows(ctx, s.db, owner)
	if e != nil {
		return e
	}
	next, e := validateOrganization(old, p)
	if e != nil {
		return e
	}
	prepared := map[string]retention.Prepared{}
	committed := false
	defer func() {
		if !committed {
			for _, v := range prepared {
				s.abort(v)
			}
		}
	}()
	for _, c := range p.Changes {
		before, after := old[c.ID], next[c.ID]
		ids, kinds, e := cardAssets(after.data)
		if e != nil {
			return e
		}
		carried, oldKinds, e := cardAssets(before.data)
		if e != nil {
			return e
		}
		added := []string{}
		for _, id := range ids {
			if !slices.Contains(carried, id) {
				added = append(added, id)
			}
		}
		if len(added) == 0 {
			continue
		}
		// Keep old parent-image pins as well as all candidates. No removal request.
		retained := append([]string{}, carried...)
		for _, id := range added {
			retained = append(retained, id)
		}
		scope := c.ID
		if before.source.Valid {
			scope = before.source.String
		}
		for id, kind := range oldKinds {
			kinds[id] = kind
		}
		slices.Sort(retained)
		empty := []string{}
		change := assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "card", ResourceID: c.ID, ScopeID: scope, Expected: c.Expected, Assets: retained, MetadataAssets: &retained, CarriedAssets: &empty}
		v, e := s.References.Prepare(ctx, owner, change)
		var problem *fault.Error
		if errors.As(e, &problem) && problem.Code == "reference_projection_required" {
			// Legacy cards can lack a native reference set. Verify the exact saved
			// originals and register that existing revision before changing it.
			s.abort(v)
			e = s.verifyOrganizationProjection(ctx, owner, c.ID, before, scope)
			if e == nil {
				change.RequestID = uuid.NewString()
				v, e = s.References.Prepare(ctx, owner, change)
			}
		}
		if e != nil {
			return e
		}
		prepared[c.ID] = v
		if v.Metadata == nil {
			return errors.New("missing added-image metadata")
		}
		for _, a := range *v.Metadata {
			kind := kinds[a.ID]
			if kind == "model" && a.MIMEType != "model/gltf-binary" || kind != "model" && a.Kind != kind {
				return errors.New("card media type mismatch")
			}
			original, e := s.CardFiles.Describe(ctx, owner, a.ID)
			if e != nil {
				return e
			}
			if original.Revision != a.Revision {
				return errors.New("image revision changed")
			}
			after.media[a.ID] = nil
			if original.ProjectID.Valid {
				after.media[a.ID] = original.ProjectID.String
			}
		}
		for _, id := range added {
			if _, ok := after.media[id]; !ok {
				return errors.New("missing image descriptor")
			}
		}
		next[c.ID] = after
	}
	e = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		current, e := organizationRows(ctx, tx, owner)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(current, old) {
			return errors.New("library changed after preparation")
		}
		for _, c := range p.Changes {
			r := next[c.ID]
			raw, _ := json.Marshal(r.data)
			media, _ := json.Marshal(r.media)
			res, e := tx.ExecContext(ctx, `UPDATE visual_asset_cards SET data=?,media_projects=?,revision=revision+1 WHERE owner_user_id=? AND id=? AND revision=?`, string(raw), string(media), owner, c.ID, c.Expected)
			if e != nil {
				return e
			}
			n, e := res.RowsAffected()
			if e != nil {
				return e
			}
			if n != 1 {
				return errors.New("card revision conflict")
			}
			if v, ok := prepared[c.ID]; ok {
				if e = s.References.Record(ctx, tx, v, c.Expected+1, false); e != nil {
					return e
				}
			}
		}
		return nil
	})
	if e != nil {
		var unknown *sqlite.CommitError
		if errors.As(e, &unknown) {
			committed = true
		}
		return e
	}
	committed = true
	for _, v := range prepared {
		if e = s.References.Deliver(ctx, owner, v.RequestID); e != nil {
			return fmt.Errorf("cards saved; reference receipt %s pending: %w", v.RequestID, e)
		}
	}
	return nil
}

func (s *Projects) CheckCardOrganization(ctx context.Context, owner string, p CardOrganizationPlan) error {
	rows, e := organizationRows(ctx, s.db, owner)
	if e != nil {
		return e
	}
	_, e = validateOrganization(rows, p)
	return e
}

func (s *Projects) verifyOrganizationProjection(ctx context.Context, owner, id string, before organizationRow, scope string) error {
	ids, kinds, e := cardAssets(before.data)
	if e != nil {
		return e
	}
	empty := []string{}
	p, e := s.References.Prepare(ctx, owner, assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "card", ResourceID: id, ScopeID: scope, Expected: -1, Assets: ids, MetadataAssets: &ids, CarriedAssets: &empty})
	if e != nil {
		return e
	}
	committed := false
	defer func() {
		if !committed {
			s.abort(p)
		}
	}()
	if p.Metadata == nil || len(*p.Metadata) != len(ids) {
		return errors.New("legacy card originals not verified")
	}
	for _, a := range *p.Metadata {
		kind := kinds[a.ID]
		if kind == "model" && a.MIMEType != "model/gltf-binary" || kind != "model" && a.Kind != kind {
			return errors.New("legacy card media type mismatch")
		}
	}
	e = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		rows, e := organizationRows(ctx, tx, owner)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(rows[id], before) {
			return errors.New("legacy card changed during verification")
		}
		return s.References.Record(ctx, tx, p, before.revision, false)
	})
	if e != nil {
		var unknown *sqlite.CommitError
		if errors.As(e, &unknown) {
			committed = true
		}
		return e
	}
	committed = true
	return s.References.Deliver(ctx, owner, p.RequestID)
}
