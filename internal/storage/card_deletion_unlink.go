package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

var cardSingleFields = []string{"card_id", "design_card_id", "speaker_card_id", "scene_card_id"}
var cardMultipleFields = []string{"project_card_ids", "card_ids", "character_card_ids", "prop_card_ids"}
var cardBindingFields = []string{"character_bindings", "prop_bindings"}

func walkCardReferences(value any, path string, visit func(string, string)) {
	switch v := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			x := v[k]
			p := strings.Trim(path+" / "+k, " /")
			switch {
			case slices.Contains(cardSingleFields, k):
				if id, ok := x.(string); ok {
					visit(id, p)
				}
			case slices.Contains(cardMultipleFields, k):
				for _, id := range cardStringList(x) {
					visit(id, p)
				}
			case slices.Contains(cardBindingFields, k):
				if m, ok := x.(map[string]any); ok {
					names := []string{}
					for n := range m {
						names = append(names, n)
					}
					slices.Sort(names)
					for _, n := range names {
						if id, ok := m[n].(string); ok {
							visit(id, p+" / "+n)
						}
					}
				}
			default:
				walkCardReferences(x, p, visit)
			}
		}
	case []any:
		for _, x := range v {
			walkCardReferences(x, path, visit)
		}
	}
}
func detachCardFields(value any, deleting map[string]bool) any {
	switch v := value.(type) {
	case []any:
		out := make([]any, 0, len(v))
		for _, x := range v {
			out = append(out, detachCardFields(x, deleting))
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, x := range v {
			id, isString := x.(string)
			switch {
			case slices.Contains(cardSingleFields, k) && isString && deleting[id]:
				out[k] = nil
			case slices.Contains(cardMultipleFields, k):
				if xs, ok := x.([]any); ok {
					kept := []any{}
					for _, a := range xs {
						if id, ok := a.(string); !ok || !deleting[id] {
							kept = append(kept, a)
						}
					}
					out[k] = kept
				} else {
					out[k] = x
				}
			case slices.Contains(cardBindingFields, k):
				if m, ok := x.(map[string]any); ok {
					kept := map[string]any{}
					for n, a := range m {
						if id, ok := a.(string); !ok || !deleting[id] {
							kept[n] = a
						}
					}
					out[k] = kept
				} else {
					out[k] = x
				}
			case k == "design_references":
				if xs, ok := x.([]any); ok {
					kept := []any{}
					for _, a := range xs {
						m, _ := a.(map[string]any)
						if !deleting[fieldString(m, "card_id")] {
							kept = append(kept, detachCardFields(a, deleting))
						}
					}
					out[k] = kept
				} else {
					out[k] = x
				}
			default:
				out[k] = detachCardFields(x, deleting)
			}
		}
		if deleting[fieldString(v, "design_card_id")] {
			out["design_card_revision"] = nil
		}
		return out
	default:
		return value
	}
}

var frozenCardAssetPattern = regexp.MustCompile(`[a-fA-F0-9]{8}(?:-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}`)

func cardFrozenMedia(ctx context.Context, q deletionQuery, owner string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, spec := range []struct {
		table, cols string
		owned       bool
	}{
		{"visual_canvas_documents", "nodes", false}, {"visual_scripts", "episodes", false}, {"visual_previs_scenes", "document", false}, {"visual_storyboards", "shots", false}, {"visual_creation_links", "scenes,objects", false},
		{"visual_generation_tasks", "request_payload,input_revision,result_asset_id", true}, {"visual_generation_batches", "source_items,result_asset_id", true}, {"visual_node_outputs", "asset_id,inspection_asset_id,input_snapshot,input_revision", false},
	} {
		fields := strings.Split(spec.cols, ",")
		cols := []string{}
		for _, f := range fields {
			cols = append(cols, "CAST(d."+f+" AS TEXT)")
		}
		where := " FROM " + spec.table + " d JOIN visual_workshop_projects p ON p.id=d.project_id WHERE p.owner_user_id=?"
		if spec.owned {
			where = " FROM " + spec.table + " d WHERE d.owner_user_id=?"
		}
		rows, e := q.QueryContext(ctx, "SELECT "+strings.Join(cols, ",")+where, owner)
		if e != nil {
			return nil, e
		}
		for rows.Next() {
			vs := make([]sql.NullString, len(fields))
			args := make([]any, len(vs))
			for i := range vs {
				args[i] = &vs[i]
			}
			if e = rows.Scan(args...); e != nil {
				break
			}
			for _, v := range vs {
				for _, id := range frozenCardAssetPattern.FindAllString(v.String, -1) {
					out[id] = true
				}
			}
		}
		re := rows.Err()
		rows.Close()
		if e != nil {
			return nil, e
		}
		if re != nil {
			return nil, re
		}
	}
	return out, nil
}

type preparedCardDeletion struct {
	Value    retention.Prepared
	Revision int64
	Deleted  bool
}

func (s *CardDeletions) prepare(ctx context.Context, owner string, snap cardDeleteSnapshot, selected map[string]bool, retained []deletionCardRow, fresh func(context.Context) error) (out []preparedCardDeletion, err error) {
	if s.Projects.References == nil {
		return nil, cardDeletionUnconfirmed()
	}
	out = []preparedCardDeletion{}
	defer func() {
		if err != nil {
			s.abortPrepared(out)
		}
	}()
	add := func(change assets.ReferenceChange, revision int64, deleted bool) error {
		if e := fresh(ctx); e != nil {
			return e
		}
		p, e := s.Projects.References.Prepare(ctx, owner, change)
		if e != nil {
			return e
		}
		out = append(out, preparedCardDeletion{Value: p, Revision: revision, Deleted: deleted})
		return fresh(ctx)
	}
	// Card pins created by the Go writer must move in the same outcome journal as
	// the account card deletion / main-card succession, even without file cleanup.
	empty := []string{}
	for _, c := range snap.Cards {
		ids := []string{}
		changed := selected[c.ID]
		if !changed {
			for _, next := range retained {
				if next.ID == c.ID && (hashValue(next.Data) != hashValue(c.Data) || hashValue(next.Media) != hashValue(c.Media)) {
					changed = true
					for id := range cardMedia(next) {
						ids = append(ids, id)
					}
					break
				}
			}
		}
		if !changed {
			continue
		}
		slices.Sort(ids)
		change := assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "card", ResourceID: c.ID, ScopeID: c.ID, Expected: c.Revision, Assets: ids, MetadataAssets: &ids, CarriedAssets: &empty}
		if e := add(change, c.Revision+1, selected[c.ID]); e != nil {
			return out, e
		}
	}
	for _, d := range snap.Docs {
		if d.Count == 0 || d.Spec.table != "visual_canvas_documents" {
			continue
		}
		raw, e := json.Marshal(d.After["nodes"])
		if e != nil {
			return out, e
		}
		var nodes []entityedit.Item
		if e = json.Unmarshal(raw, &nodes); e != nil {
			return out, e
		}
		ids, e := project.ExistingCanvasAssets(nodes)
		if e != nil {
			return out, e
		}
		history, e := s.Projects.HistoryCanvasAssets(ctx, owner, d.Project, canvasEntityIDs(nodes), "")
		if e != nil {
			return out, e
		}
		for _, id := range history {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		if len(ids) > 10000 {
			return out, cardDeletionUnconfirmed()
		}
		metadata := []string{}
		change := assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "canvas", ResourceID: d.Project, Expected: d.Revision, Assets: ids, MetadataAssets: &metadata, CarriedAssets: &ids}
		if e = add(change, d.Revision+1, false); e != nil {
			return out, e
		}
	}
	return out, nil
}
func (s *CardDeletions) abortPrepared(prepared []preparedCardDeletion) {
	for _, p := range prepared {
		s.Projects.abort(p.Value)
	}
}
func canvasEntityIDs(nodes []entityedit.Item) []string {
	ids := []string{}
	for _, node := range nodes {
		ids = append(ids, entityedit.ID(node))
	}
	return ids
}
