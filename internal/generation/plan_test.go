package generation

import (
	"bytes"
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

func planFixture(t *testing.T, kind string, seed bool) (generationinput.Request, Snapshot, protocol.GenerationModel) {
	t.Helper()
	raw := `{"kind":"` + kind + `","model_id":"model","prompt":"fixture private prompt","reference_asset_ids":["asset-b","asset-a"]}`
	if kind == "video" {
		raw = `{"kind":"video","model_id":"model","mode":"reference","prompt":"fixture private prompt","reference_asset_ids":["asset-b","asset-a"]}`
	}
	if seed {
		raw = strings.TrimSuffix(raw, "}") + `,"seed":9007199254740993}`
	}
	request, err := generationinput.Normalize(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := generationinput.Resolve(request, generationinput.Facts{ProjectID: "project"}, generationinput.DefaultRules())
	if err != nil {
		t.Fatal(err)
	}
	resolved.Titles = map[string]string{"asset-a": "first", "foreign": "not requested"}
	frozen, err := project.FreezeGenerationInput(entityedit.Item{"id": json.RawMessage(`"unbound"`), "kind": json.RawMessage(`"` + kind + `"`)}, nil, nil, request.Arguments)
	if err != nil {
		t.Fatal(err)
	}
	return request, Snapshot{OwnerID: "owner", ProjectID: "project", Resolved: resolved, InputRevision: frozen}, protocol.GenerationModel{ModelID: "model", ProviderID: "provider", ProviderKind: "provider-kind", ProviderName: "provider", ModelSlug: "slug"}
}
func TestImmutablePlansKeepBatchIdentitiesSeedsAndOriginalFieldSets(t *testing.T) {
	for _, count := range []int{1, 4, 9} {
		t.Run(big.NewInt(int64(count)).String(), func(t *testing.T) {
			original, snapshot, selection := planFixture(t, "image", true)
			before, _ := json.Marshal([]any{original, snapshot, selection})
			plan, err := Build("project", selection, original, snapshot, count)
			if err != nil {
				t.Fatal(err)
			}
			if plan.ID() == "" || plan.Project() != "project" || len(plan.Digest()) != 64 || !plan.MatchesSnapshot(snapshot) {
				t.Fatal("plan binding")
			}
			if _, err = json.Marshal(plan); err == nil {
				t.Fatal("private plan exposed as DTO")
			}
			tasks, err := plan.Tasks()
			if err != nil || len(tasks) != count {
				t.Fatal(err)
			}
			references, _ := plan.References()
			if strings.Join(references, ",") != "asset-a,asset-b" {
				t.Fatal(references)
			}
			ids := map[string]bool{}
			revisions := map[string]bool{}
			for i, task := range tasks {
				if task.ID == "" || ids[task.ID] || task.ID == plan.ID() {
					t.Fatal("task UUID reused")
				}
				ids[task.ID] = true
				arguments, err := object(task.Request.Arguments)
				if err != nil {
					t.Fatal(err)
				}
				expected := new(big.Int)
				expected.SetString("9007199254740993", 10)
				if count > 1 {
					expected.Add(expected, big.NewInt(int64(i)))
				}
				if string(arguments["seed"]) != expected.String() || string(arguments["canvas_node_id"]) != "null" || string(arguments["expected_canvas_revision"]) != "null" {
					t.Fatal(string(task.Request.Arguments))
				}
				if strings.Join(task.Request.ExplicitFields, ",") != strings.Join(original.ExplicitFields, ",") {
					t.Fatal("original field set changed")
				}
				input, err := object(task.InputRevision)
				if err != nil {
					t.Fatal(err)
				}
				rid := text(input["id"])
				if rid == "" || revisions[rid] {
					t.Fatal("input revision UUID reused")
				}
				revisions[rid] = true
				draft, _ := object(input["draft"])
				if string(draft["seed"]) != expected.String() || text(input["submitted_prompt"]) != "fixture private prompt" {
					t.Fatal(string(task.InputRevision))
				}
				if count == 1 {
					if len(task.ReferenceTitles) != 1 || task.ReferenceTitles["asset-a"] != "first" {
						t.Fatal(task.ReferenceTitles)
					}
				} else if len(task.ReferenceTitles) != 0 {
					t.Fatal("batch inherited single-task names")
				}
			}
			resources := map[string]protocol.Resource{"asset-a": {ID: "resource-a", ApplicationID: "dsh-visual-workshop"}, "asset-b": {ID: "resource-b", ApplicationID: "dsh-visual-workshop"}}
			executions, err := plan.Executions(resources)
			if err != nil || len(executions) != count {
				t.Fatal(err)
			}
			for id, execution := range executions {
				if id != execution.RequestID || execution.SessionID != "project" || strings.Join(execution.ResourceIDs, ",") != "resource-a,resource-b" {
					t.Fatal("Core identity or scope changed")
				}
				refs, _ := execution.Parameters["reference_asset_ids"].([]string)
				if strings.Join(refs, ",") != "resource-b,resource-a" {
					t.Fatal("reference parameter order changed")
				}
			}
			first, _ := plan.PrivateJSON()
			tasks[0].Request.Arguments[0] = '!'
			tasks[0].ReferenceTitles["changed"] = "yes"
			again, _ := plan.PrivateJSON()
			if !bytes.Equal(first, again) {
				t.Fatal("caller mutated immutable plan")
			}
			after, _ := json.Marshal([]any{original, snapshot, selection})
			if !bytes.Equal(before, after) {
				t.Fatal("plan rewrote original facts")
			}
		})
	}
}
func TestPlanFingerprintIgnoresOnlyRevisionIdentityAndRejectsDrift(t *testing.T) {
	request, snapshot, selection := planFixture(t, "image", false)
	plan, err := Build("project", selection, request, snapshot, 4)
	if err != nil {
		t.Fatal(err)
	}
	changed := snapshot
	revision, _ := object(snapshot.InputRevision)
	revision["id"] = json.RawMessage(`"new-read-id"`)
	changed.InputRevision, _ = json.Marshal(revision)
	if !plan.MatchesSnapshot(changed) {
		t.Fatal("random snapshot identity caused false conflict")
	}
	revision["submitted_prompt"] = json.RawMessage(`"new prompt"`)
	changed.InputRevision, _ = json.Marshal(revision)
	if plan.MatchesSnapshot(changed) {
		t.Fatal("changed input snapshot accepted")
	}
	tasks, _ := plan.Tasks()
	for _, task := range tasks {
		args, _ := object(task.Request.Arguments)
		if string(args["seed"]) != "null" {
			t.Fatal("null seed was chosen again")
		}
	}
	for _, count := range []int{0, 2, 10} {
		if _, err := Build("project", selection, request, snapshot, count); err == nil {
			t.Fatal("invalid batch admitted")
		}
	}
	request, snapshot, selection = planFixture(t, "video", false)
	if _, err := Build("project", selection, request, snapshot, 4); err == nil {
		t.Fatal("non-image batch admitted")
	}
	selection.ModelID = "other"
	if _, err := Build("project", selection, request, snapshot, 1); err == nil {
		t.Fatal("model selection changed")
	}
}
