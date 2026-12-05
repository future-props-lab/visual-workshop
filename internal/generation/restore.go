package generation

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"slices"

	"github.com/future-props-lab/visual-workshop/internal/coregeneration"
	"github.com/google/uuid"
)

// RestorePlan reads a known native private record. The expected digest must
// come from its owning durable decision, never an HTTP caller. It restores
// immutable data only: neither an upload nor a dispatch permit can be restored.
// Historical Source records have a different format and are not reinterpreted.
func RestorePlan(raw json.RawMessage, expected string) (Plan, error) {
	if len(raw) == 0 || len(raw) > maxPrivatePlanBytes {
		return Plan{}, invalid()
	}
	sum := sha256.Sum256(raw)
	if expected != hex.EncodeToString(sum[:]) {
		return Plan{}, invalid()
	}
	var d planDocument
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var extra any
	if decoder.Decode(&d) != nil || decoder.Decode(&extra) != io.EOF {
		return Plan{}, invalid()
	}
	canonical, err := json.Marshal(d)
	if err != nil || !bytes.Equal(canonical, raw) || d.Format != "native-visual-generation-plan-v1" || !uuid4(d.ID) || !identifier.MatchString(d.Owner) || !identifier.MatchString(d.Project) || !slices.Contains([]int{1, 4, 9}, len(d.Tasks)) || len(d.References) > coregeneration.MaxUploadReferences || !slices.IsSorted(d.References) {
		return Plan{}, invalid()
	}
	inputHash, err := hex.DecodeString(d.InputSHA256)
	if err != nil || len(inputHash) != 32 || hex.EncodeToString(inputHash) != d.InputSHA256 || d.Model.ModelID == "" || d.Model.ProviderID == "" || d.Model.ProviderKind == "" || d.Model.ModelSlug == "" {
		return Plan{}, invalid()
	}
	if len(d.Originals) > 0 && !originalSet(d, d.Originals) {
		return Plan{}, invalid()
	}
	seen := map[string]bool{d.ID: true}
	revisions := map[string]bool{}
	for i, id := range d.References {
		if !identifier.MatchString(id) || i > 0 && id == d.References[i-1] {
			return Plan{}, invalid()
		}
	}
	for _, task := range d.Tasks {
		arguments, err := object(task.Request.Arguments)
		if err != nil || !uuid4(task.ID) || seen[task.ID] || text(arguments["model_id"]) != d.Model.ModelID || !slices.Contains([]string{"image", "video", "audio"}, text(arguments["kind"])) || len(d.Tasks) > 1 && text(arguments["kind"]) != "image" || string(arguments["canvas_node_id"]) != "null" || string(arguments["expected_canvas_revision"]) != "null" {
			return Plan{}, invalid()
		}
		seen[task.ID] = true
		ids, err := coregeneration.ReferenceIDs(task.Request)
		if err != nil || !slices.Equal(ids, d.References) || !slices.Equal(task.Request.ExplicitFields, d.Original.ExplicitFields) {
			return Plan{}, invalid()
		}
		revision, err := object(task.InputRevision)
		if err != nil || !uuid4(text(revision["id"])) || revisions[text(revision["id"])] || text(revision["kind"]) != text(arguments["kind"]) {
			return Plan{}, invalid()
		}
		revisions[text(revision["id"])] = true
		for id := range task.ReferenceTitles {
			if len(d.Tasks) > 1 || !slices.Contains(d.References, id) {
				return Plan{}, invalid()
			}
		}
	}
	return Plan{raw: append(json.RawMessage{}, raw...), digest: expected}, nil
}

func uuid4(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id.Version() == 4 && id.String() == value
}
