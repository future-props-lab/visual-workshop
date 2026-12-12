package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func (s *Projects) PutCardImages(ctx context.Context, owner, projectID, id string, in project.CardImageUpdate, fresh func(context.Context) error) (json.RawMessage, error) {
	if projectID == "" || in.Confirmation != nil {
		return nil, fault.New(422, "visual_card_update_scope", "需要当前项目的设定卡")
	}
	return s.updateCard(ctx, owner, projectID, id, in, nil, fresh)
}

func (s *Projects) PutLibraryCard(ctx context.Context, owner, id, request string, in project.CardImageUpdate, fresh func(context.Context) error) (json.RawMessage, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	receipt := operations.Scope{Owner: owner, Kind: "visual", Resource: id, Request: request, Fingerprint: hex.EncodeToString(sum[:])}
	return s.updateCard(ctx, owner, "", id, in, &receipt, fresh)
}

func (s *Projects) updateCard(ctx context.Context, owner, projectID, id string, in project.CardImageUpdate, receipt *operations.Scope, fresh func(context.Context) error) (json.RawMessage, error) {
	if in.Expected < 0 {
		return nil, fault.New(422, "validation_error", "需要非负设定卡版本")
	}
	if err := fresh(ctx); err != nil {
		return nil, err
	}
	settings := ProjectSettings{Projects: s}
	if receipt != nil {
		prior, found, err := cardReceipt(ctx, s.db, *receipt, int64(in.Expected)+1)
		if err != nil || found {
			return prior, err
		}
	}
	var before project.CardData
	current, err := settings.loadCard(ctx, s.db, owner, id)
	if err != nil {
		return nil, err
	}
	if current.Revision != int64(in.Expected) {
		return nil, fault.New(409, "visual_card_conflict", "设定卡已更新，请保留草稿并重新读取")
	}
	raw, err := json.Marshal(current.Data)
	if err != nil || json.Unmarshal(raw, &before) != nil {
		return nil, fault.New(409, "card_invalid", "原设定卡结构无效")
	}
	next := in.Data
	if before.Kind != next.Kind || before.Archived != next.Archived || !reflect.DeepEqual(before.Parent, next.Parent) || !reflect.DeepEqual(before.ParentAsset, next.ParentAsset) || !reflect.DeepEqual(before.Source, next.Source) || !slices.Equal(before.CandidateTasks, next.CandidateTasks) {
		return nil, fault.New(422, "visual_card_update_scope", "请保留设定卡类型、来源、父版本、生成任务及归档状态")
	}
	if projectID != "" {
		if before.Archived {
			return nil, fault.New(409, "card_archived", "归档设定卡不能更新采用图")
		}
		if !reflect.DeepEqual(before.Model, next.Model) || !reflect.DeepEqual(before.Voice, next.Voice) {
			return nil, fault.New(422, "visual_card_update_scope", "请在设定库管理语音与模型")
		}
		if next.Adopted != nil && !slices.Contains(next.CandidateAssets, *next.Adopted) {
			return nil, fault.New(422, "visual_card_reference", "采用图必须在候选图片中")
		}
		if slices.ContainsFunc(before.CandidateAssets, func(a string) bool { return !slices.Contains(next.CandidateAssets, a) }) {
			return nil, fault.New(422, "visual_card_history", "更新采用图须保留已有候选图片")
		}
	}
	syncText := projectID == "" && (before.Title != next.Title || before.Design != next.Design)
	check := func(q canvasHistoryQuery) error {
		if projectID != "" {
			canvas, err := loadCanvas(ctx, q, owner, projectID)
			if err != nil {
				return err
			}
			if err = canvasAdmission(ctx, q, owner, projectID); err != nil {
				return err
			}
			if !slices.Contains(canvas.Cards, id) {
				return fault.New(422, "project_card_required", "请先将设定卡收录到当前项目")
			}
		}
		saved, err := settings.loadCard(ctx, q, owner, id)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(current, saved) {
			return fault.New(409, "visual_card_conflict", "设定卡已更新，请重新读取")
		}
		if syncText {
			impact, err := settings.impact(ctx, q, owner, "", "", id)
			if err != nil {
				return err
			}
			affected := impact["affected"].([]impactItem)
			if len(affected) > 0 || in.Confirmation != nil {
				if err = confirmImpact(impact, in.Confirmation); err != nil {
					return err
				}
			}
			for _, target := range affected {
				if err = canvasAdmission(ctx, q, owner, target.ProjectID); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err = check(s.db); err != nil {
		return nil, err
	}
	if projectID == "" {
		if err = s.keepCardImages(ctx, owner, before, &next, fresh); err != nil {
			return nil, err
		}
	}
	oldAssets, _, err := cardAssets(before)
	if err != nil {
		return nil, err
	}
	emptyPrevious := projectID == "" && len(current.Media) == 0 && len(oldAssets) == 0 && len(before.CandidateTasks) == 0
	c := cardWrite{emptyPrevious: emptyPrevious, owner: owner, projectID: projectID, id: id, expected: current.Revision, source: current.Project, data: next, receipt: receipt, synchronize: syncText}
	return s.writeCard(ctx, c, fresh, func(tx *sql.Tx) error { return check(tx) })
}

// An import can replace a project ID with a byte-identical library ID. Keep
// every omitted historical image unless the retained originals prove equivalence.
func (s *Projects) keepCardImages(ctx context.Context, owner string, before project.CardData, next *project.CardData, fresh func(context.Context) error) error {
	if next.Adopted != nil && !slices.Contains(next.CandidateAssets, *next.Adopted) {
		next.CandidateAssets = append([]string{*next.Adopted}, next.CandidateAssets...)
	}
	previous := slices.Clone(before.CandidateAssets)
	if before.Adopted != nil && !slices.Contains(previous, *before.Adopted) {
		previous = append(previous, *before.Adopted)
	}
	omitted := slices.DeleteFunc(previous, func(id string) bool { return slices.Contains(next.CandidateAssets, id) })
	if len(omitted) > 0 && len(next.CandidateAssets) > 0 {
		source, ok := s.CardFiles.(interface {
			ContentIdentities(context.Context, string, []string, assets.ProjectScope, func(context.Context) error) (assets.ContentIdentities, error)
		})
		if !ok {
			return fault.New(503, "content_identity_unavailable", "无法核对候选图原件")
		}
		identities, err := source.ContentIdentities(ctx, owner, omitted, assets.VisualProject, fresh)
		if err != nil {
			return err
		}
		for _, item := range identities.Items {
			if slices.ContainsFunc(next.CandidateAssets, func(id string) bool { return slices.Contains(item.EquivalentIDs, id) }) {
				omitted = slices.DeleteFunc(omitted, func(id string) bool { return id == item.AssetID })
			}
		}
	}
	if len(next.CandidateAssets)+len(omitted) > 80 {
		return fault.New(422, "visual_card_candidate_limit", "保留已有候选图后超过 80 张，请先整理候选图")
	}
	next.CandidateAssets = append(next.CandidateAssets, omitted...)
	return nil
}
