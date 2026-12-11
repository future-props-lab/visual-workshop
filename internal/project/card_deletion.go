package project

import (
	"encoding/json"
	"regexp"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/google/uuid"
)

type CardSelection struct {
	Cards []string `json:"card_ids"`
	Force bool     `json:"force_unlink"`
}
type CardDeletionInput struct {
	CardSelection
	Request       string            `json:"request_id"`
	Preview       []string          `json:"preview_card_ids"`
	Confirmation  string            `json:"confirmation"`
	Replacements  map[string]string `json:"main_card_replacements"`
	DeleteFiles   bool              `json:"delete_files"`
	FileRevisions map[string]int64  `json:"file_revisions"`
}
type CardUse struct {
	Project  string `json:"project_id"`
	Title    string `json:"project_title"`
	Location string `json:"location"`
}
type ManagedCard struct {
	Card     json.RawMessage `json:"card"`
	InScope  bool            `json:"in_scope"`
	Uses     []CardUse       `json:"uses"`
	Blocked  string          `json:"blocked_reason"`
	CanForce bool            `json:"can_force_unlink"`
}
type DetachedDocument struct {
	Project  string `json:"project_id"`
	Title    string `json:"project_title"`
	ID       string `json:"document_id"`
	Kind     string `json:"kind"`
	Revision int64  `json:"revision"`
	Count    int    `json:"detached_references"`
}
type CardDeletionImpact struct {
	Confirmation string                     `json:"confirmation"`
	Cards        []ManagedCard              `json:"cards"`
	Files        []assets.VisualCleanupFile `json:"files"`
	FilesError   string                     `json:"files_error"`
	Detached     []DetachedDocument         `json:"detached_documents"`
}

func ValidCardSelection(ids []string) bool {
	if len(ids) < 1 || len(ids) > 500 {
		return false
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if _, e := uuid.Parse(id); e != nil || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}
func DecodeCardSelection(raw json.RawMessage) (out CardSelection, err error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return out, cardDeleteInvalid()
	}
	for k := range fields {
		if k != "card_ids" && k != "force_unlink" {
			return out, cardDeleteInvalid()
		}
	}
	if e := json.Unmarshal(raw, &out); e != nil {
		return out, cardDeleteInvalid()
	}
	if !ValidCardSelection(out.Cards) || string(fields["force_unlink"]) == "null" {
		return out, cardDeleteInvalid()
	}
	return out, nil
}
func DecodeCardDeletion(raw json.RawMessage) (out CardDeletionInput, err error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return out, cardDeleteInvalid()
	}
	for k := range fields {
		if !slices.Contains([]string{"card_ids", "force_unlink", "request_id", "preview_card_ids", "confirmation", "main_card_replacements", "delete_files", "file_revisions"}, k) {
			return out, cardDeleteInvalid()
		}
		if string(fields[k]) == "null" {
			return out, cardDeleteInvalid()
		}
	}
	if e := json.Unmarshal(raw, &out); e != nil {
		return out, cardDeleteInvalid()
	}
	if !ValidCardSelection(out.Cards) || !ValidCardSelection(out.Preview) || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(out.Confirmation) {
		return out, cardDeleteInvalid()
	}
	if _, e := uuid.Parse(out.Request); e != nil {
		return out, cardDeleteInvalid()
	}
	if out.Replacements == nil {
		out.Replacements = map[string]string{}
	}
	if out.FileRevisions == nil {
		out.FileRevisions = map[string]int64{}
	}
	if len(out.Replacements) > 500 || len(out.FileRevisions) > 100000 {
		return out, cardDeleteInvalid()
	}
	for a, b := range out.Replacements {
		if _, e := uuid.Parse(a); e != nil {
			return out, cardDeleteInvalid()
		}
		if _, e := uuid.Parse(b); e != nil {
			return out, cardDeleteInvalid()
		}
	}
	for id, v := range out.FileRevisions {
		if _, e := uuid.Parse(id); e != nil || v < 0 {
			return out, cardDeleteInvalid()
		}
	}
	return out, nil
}
func cardDeleteInvalid() error {
	return fault.New(422, "validation_error", "删除需要有效且不重复的卡片、预览证明和明确文件版本")
}
