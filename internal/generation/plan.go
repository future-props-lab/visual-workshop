// Package generation owns Visual generation planning. Plans are immutable local
// data, not permits to access an original, commit a canvas or issue a model call.
package generation

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/coregeneration"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
	"github.com/google/uuid"
)

type Snapshot struct {
	OwnerID       string
	ProjectID     string
	Resolved      generationinput.Resolved
	InputRevision json.RawMessage
}
type Task struct {
	ID              string                  `json:"id"`
	Request         generationinput.Request `json:"request"`
	ReferenceTitles map[string]string       `json:"reference_titles"`
	InputRevision   json.RawMessage         `json:"input_revision"`
}
type planDocument struct {
	Format      string                   `json:"format"`
	ID          string                   `json:"id"`
	Owner       string                   `json:"owner"`
	Project     string                   `json:"project"`
	Model       protocol.GenerationModel `json:"model"`
	Tasks       []Task                   `json:"tasks"`
	References  []string                 `json:"references"`
	InputSHA256 string                   `json:"input_sha256"`
	Original    generationinput.Request  `json:"original"`
	Originals   []Original               `json:"originals,omitempty"`
}
type Plan struct {
	raw    json.RawMessage
	digest string
}

// Native storage also retains immutable editor provenance, unlike the smaller
// Source peer transport plan. Bound its private record independently.
const MaxPrivatePlanBytes = 16 << 20
const maxPrivatePlanBytes = MaxPrivatePlanBytes

var identifier = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func invalid() error {
	return fault.New(409, "generation_plan_conflict", "生成计划、输入快照或模型选择不匹配")
}
func (Plan) Format(s fmt.State, _ rune)   { fmt.Fprint(s, "<private immutable Visual generation plan>") }
func (Plan) MarshalJSON() ([]byte, error) { return nil, invalid() }
func object(raw json.RawMessage) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	var value map[string]json.RawMessage
	var extra any
	if d.Decode(&value) != nil || value == nil || d.Decode(&extra) != io.EOF {
		return nil, invalid()
	}
	return value, nil
}
func text(raw json.RawMessage) string { var s string; _ = json.Unmarshal(raw, &s); return s }

// SnapshotFingerprint ignores only the newly allocated input-revision identity.
// A commit can resolve the same original request again and compare all actual
// editor/upstream facts without substituting a newer draft or output.
func SnapshotFingerprint(snapshot Snapshot) (string, error) {
	revision, err := object(snapshot.InputRevision)
	if err != nil {
		return "", err
	}
	delete(revision, "id")
	raw, err := json.Marshal(struct {
		Owner, Project string
		Resolved       generationinput.Resolved
		Revision       map[string]json.RawMessage
	}{snapshot.OwnerID, snapshot.ProjectID, snapshot.Resolved, revision})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// Build freezes one single task or a four/nine image batch. Its input must have
// been resolved from one owner-scoped SQL snapshot. The native format has its
// own fingerprint; old Source plan bytes/digests are never recomputed by it.
func Build(project string, selection protocol.GenerationModel, original generationinput.Request, snapshot Snapshot, count int) (Plan, error) {
	var out Plan
	if !identifier.MatchString(project) || !identifier.MatchString(snapshot.OwnerID) || snapshot.ProjectID != project || len(snapshot.Resolved.Inputs) > 1000 || selection.ModelID == "" || selection.ProviderID == "" || selection.ProviderKind == "" || selection.ModelSlug == "" || !slices.Contains([]int{1, 4, 9}, count) {
		return out, invalid()
	}
	originalFields, err := generationinput.Normalize(original.Arguments)
	if err != nil {
		return out, err
	}
	if len(original.ExplicitFields) > 30 || !slices.IsSorted(original.ExplicitFields) {
		return out, invalid()
	}
	for i, field := range original.ExplicitFields {
		if !slices.Contains(originalFields.ExplicitFields, field) || i > 0 && field == original.ExplicitFields[i-1] {
			return out, invalid()
		}
	}
	rawOriginal, err := object(original.Arguments)
	if err != nil {
		return out, err
	}
	arguments, err := object(snapshot.Resolved.Request.Arguments)
	if err != nil {
		return out, err
	}
	kind := text(arguments["kind"])
	if (kind != "image" && kind != "video" && kind != "audio") || count > 1 && kind != "image" || text(arguments["model_id"]) != selection.ModelID || text(rawOriginal["model_id"]) != selection.ModelID || text(rawOriginal["kind"]) != kind {
		return out, invalid()
	}
	revision, err := object(snapshot.InputRevision)
	if err != nil || text(revision["kind"]) != kind {
		return out, invalid()
	}
	if status := text(revision["status"]); status != "complete" && status != "partial" && status != "recovered" {
		return out, invalid()
	}
	references, err := coregeneration.ReferenceIDs(snapshot.Resolved.Request)
	if err != nil {
		return out, err
	}
	if len(references) > coregeneration.MaxUploadReferences {
		return out, fault.New(422, "generation_reference_limit", "当前Core单次生成最多接收30份原件")
	}
	arguments["canvas_node_id"] = json.RawMessage(`null`)
	arguments["expected_canvas_revision"] = json.RawMessage(`null`)
	baseArgs, err := json.Marshal(arguments)
	if err != nil {
		return out, err
	}
	allowed := map[string]bool{}
	for _, id := range references {
		allowed[id] = true
	}
	titles := map[string]string{}
	if count == 1 {
		for id, title := range snapshot.Resolved.Titles {
			if allowed[id] {
				titles[id] = title
			}
		}
	}
	document := planDocument{Format: "native-visual-generation-plan-v1", ID: uuid.NewString(), Owner: snapshot.OwnerID, Project: project, Model: selection, Tasks: []Task{}, References: references}
	document.Original = generationinput.Request{Arguments: append(json.RawMessage{}, originalFields.Arguments...), ExplicitFields: append([]string{}, original.ExplicitFields...), WorkflowFields: append([]string{}, original.WorkflowFields...)}
	document.InputSHA256, err = SnapshotFingerprint(snapshot)
	if err != nil {
		return out, err
	}
	for index := range count {
		childArgs, err := object(baseArgs)
		if err != nil {
			return out, err
		}
		if count > 1 && len(childArgs["seed"]) > 0 && string(childArgs["seed"]) != "null" {
			seed, ok := new(big.Int).SetString(string(childArgs["seed"]), 10)
			if !ok || seed.Sign() < 0 {
				return out, invalid()
			}
			seed.Add(seed, big.NewInt(int64(index)))
			childArgs["seed"] = json.RawMessage(seed.String())
		}
		payload, err := json.Marshal(childArgs)
		if err != nil {
			return out, err
		}
		childRevision, err := object(snapshot.InputRevision)
		if err != nil {
			return out, err
		}
		childRevision["id"], _ = json.Marshal(uuid.NewString())
		childRevision["submitted_prompt"] = childArgs["prompt"]
		if seed, ok := childArgs["seed"]; ok {
			draft, err := object(childRevision["draft"])
			if err != nil {
				return out, err
			}
			draft["seed"] = seed
			childRevision["draft"], err = json.Marshal(draft)
			if err != nil {
				return out, err
			}
		}
		frozenRevision, err := json.Marshal(childRevision)
		if err != nil {
			return out, err
		}
		document.Tasks = append(document.Tasks, Task{ID: uuid.NewString(), Request: generationinput.Request{Arguments: payload, ExplicitFields: append([]string{}, original.ExplicitFields...), WorkflowFields: append([]string{}, snapshot.Resolved.Request.WorkflowFields...)}, ReferenceTitles: titles, InputRevision: frozenRevision})
	}
	out.raw, err = json.Marshal(document)
	if err != nil || len(out.raw) > maxPrivatePlanBytes {
		return Plan{}, invalid()
	}
	sum := sha256.Sum256(out.raw)
	out.digest = hex.EncodeToString(sum[:])
	return out, nil
}
func (p Plan) document() (planDocument, error) {
	var out planDocument
	if len(p.raw) == 0 || json.Unmarshal(p.raw, &out) != nil || out.Format != "native-visual-generation-plan-v1" {
		return out, invalid()
	}
	sum := sha256.Sum256(p.raw)
	if hex.EncodeToString(sum[:]) != p.digest {
		return out, invalid()
	}
	return out, nil
}
func (p Plan) PrivateJSON() (json.RawMessage, error) {
	if _, err := p.document(); err != nil {
		return nil, err
	}
	return append(json.RawMessage{}, p.raw...), nil
}
func (p Plan) Digest() string                { return p.digest }
func (p Plan) ID() string                    { d, _ := p.document(); return d.ID }
func (p Plan) Project() string               { d, _ := p.document(); return d.Project }
func (p Plan) Tasks() ([]Task, error)        { d, err := p.document(); return d.Tasks, err }
func (p Plan) References() ([]string, error) { d, err := p.document(); return d.References, err }
func (p Plan) Owner() string                 { d, _ := p.document(); return d.Owner }
func (p Plan) Selection() (protocol.GenerationModel, error) {
	d, err := p.document()
	return d.Model, err
}
func (p Plan) Original() (generationinput.Request, error) {
	d, err := p.document()
	return d.Original, err
}
func (p Plan) Executions(resources map[string]protocol.Resource) (map[string]protocol.Execution, error) {
	d, err := p.document()
	if err != nil {
		return nil, err
	}
	result := map[string]protocol.Execution{}
	for _, task := range d.Tasks {
		execution, err := coregeneration.PrepareExecution(d.Project, task.ID, d.Model, task.Request, resources)
		if err != nil {
			return nil, err
		}
		result[task.ID] = execution
	}
	return result, nil
}

func (p Plan) MatchesSnapshot(snapshot Snapshot) bool {
	d, err := p.document()
	if err != nil {
		return false
	}
	digest, err := SnapshotFingerprint(snapshot)
	return err == nil && digest == d.InputSHA256
}

// Payloads are the exact local task payloads, separate from Core parameters.
// Editor provenance and batch bindings must never become supplier parameters.
func (p Plan) Payloads() (map[string]json.RawMessage, error) {
	d, err := p.document()
	if err != nil {
		return nil, err
	}
	result := map[string]json.RawMessage{}
	for index, task := range d.Tasks {
		payload, err := object(task.Request.Arguments)
		if err != nil {
			return nil, err
		}
		revision, err := object(task.InputRevision)
		if err != nil {
			return nil, err
		}
		inputs := revision["resolved_inputs"]
		if len(inputs) == 0 {
			return nil, invalid()
		}
		payload["input_snapshot"] = inputs
		if len(d.Tasks) > 1 {
			payload["generation_batch_id"], _ = json.Marshal(d.ID)
			payload["generation_batch_index"], _ = json.Marshal(index)
		}
		result[task.ID], err = json.Marshal(payload)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}
