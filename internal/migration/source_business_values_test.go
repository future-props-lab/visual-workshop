package migration

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func assetValues(t *testing.T, rule string, raw string) []string {
	t.Helper()
	v, e := parseSourceValue(rule, []byte(raw))
	if e != nil {
		t.Fatal(rule, e)
	}
	out := []string{}
	for _, r := range v.refs {
		out = append(out, r.AssetID)
	}
	sort.Strings(out)
	return out
}
func TestSourceBusinessExplicitAssetSlots(t *testing.T) {
	cases := []struct {
		name, rule, raw string
		want            []string
	}{
		{"revision and draft", "revision", `{"references":{"reference_asset_ids":["ref"],"design_references":[{"card_id":"card","asset_id":"design"}]},"draft":{"first_frame_asset_id":"draft"},"resolved_inputs":[{"asset_id":"resolved","output_id":"output"}],"id":"not-asset","submitted_prompt":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"}`, []string{"design", "draft", "ref", "resolved"}},
		{"inactive canvas design", "canvas", `[{"kind":"image","asset_id":"current","generation_draft":{"reference_order":["asset:order","edge:not-asset"],"prompt_reference_names":{"named":"名字"},"prompt_versions":[{"references":{"design_references":[{"asset_id":"old-design","card_id":"card"}],"audio_asset_ids":["old-audio"]}}]}}]`, []string{"current", "named", "old-audio", "old-design", "order"}},
		{"typed request not workflow UUID", "request", `{"reference_asset_id":"single","audio_asset_ids":["audio"],"input_snapshot":[{"asset_id":"input"}],"workflow_parameters":{"random_uuid":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"},"model_id":"not-model-asset"}`, []string{"audio", "input", "single"}},
		{"card all original media", "card", `{"adopted_asset_id":"adopted","parent_asset_id":"parent","voice_asset_id":"voice","candidate_asset_ids":["candidate"],"model_asset_key":"assets/project-models/aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa.glb","candidate_task_ids":["task"]}`, []string{"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "adopted", "candidate", "parent", "voice"}},
		{"3d strict managed path", "previs", `{"objects":[{"asset":{"path":"assets/project-models/bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb.glb"}},{"asset":{"path":"/outside/cccccccc-cccc-cccc-cccc-cccccccccccc.glb"}},{"asset":{"path":"https://example/a.glb"}}]}`, []string{"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"}},
		{"acceptance snapshot", "acceptance_snapshot", `{"criteria":[{"reference_asset_ids":["criterion"]}],"output":{"asset_id":"output"},"inputs":{"assets":[{"asset_id":"input"}],"provenance":[{"asset_id":"provenance","output_id":"not-asset"}]}}`, []string{"criterion", "input", "output", "provenance"}},
		{"evidence source", "evidence", `[{"id":"not-asset","asset_id":"sample","source_asset_id":"original"}]`, []string{"original", "sample"}},
		{"retention deleted and carried", "change", `{"resource_kind":"canvas","resource_id":"deleted-project","asset_ids":["new"],"carried_asset_ids":["old"],"metadata_asset_ids":["metadata"],"visual_project_retained_asset_ids":["kept"],"visual_evidence":{"source_asset_id":"evidence"}}`, []string{"evidence", "kept", "metadata", "new", "old"}},
		{"grid", "grid", `{"items":[{"asset_id":"one"},{"asset_id":"two"}]}`, []string{"one", "two"}},
		{"operation history", "operation", `{"nodes":[{"kind":"image","asset_id":"deleted-node-asset"}],"revision":2}`, []string{"deleted-node-asset"}},
		{"operation registered card", "operation", `{"card":{"adopted_asset_id":"card-original"},"project_card_ids":["not-asset"],"revision":4,"reused":true}`, []string{"card-original"}},
		{"cleanup historical cards", "card_list", `[{"adopted_asset_id":"before-cleanup","media_projects":{"original-provenance":"deleted-project"}}]`, []string{"before-cleanup", "original-provenance"}},
		{"storyboard no false original", "storyboard", `[{"card_ids":["aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"],"previs":{"scene_id":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb","overrides":{}},"description":"cccccccc-cccc-cccc-cccc-cccccccccccc"}]`, []string{}},
		{"script card references not originals", "script", `[{"scenes":[{"scene_card_id":"card","character_card_ids":["character"],"shots":[{"blocks":[{"speaker_card_id":"speaker","text":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"}]}]}]}]`, []string{}},
		{"metadata UUID never guessed", "metadata", `{"id":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","unknown_asset_id":"not-authorized","text":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"}`, []string{}},
		{"snapshot typed phases", "snapshot", `{"public":{"project":{"id":"project"}},"phases":[[{"table":"visual_canvas_documents","values":{"project_id":"project","nodes":[{"asset_id":"snapshot-canvas"}]}},{"table":"visual_node_outputs","values":{"project_id":"project","asset_id":"snapshot-output","input_snapshot":[{"asset_id":"snapshot-input"}]}},{"table":"visual_asset_cards","values":{"owner_user_id":"owner","project_id":null,"data":{"voice_asset_id":"snapshot-voice"},"media_projects":{}}}]]}`, []string{"snapshot-canvas", "snapshot-input", "snapshot-output", "snapshot-voice"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := assetValues(t, c.rule, c.raw)
			sort.Strings(c.want)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("%s: got %v want %v", c.rule, got, c.want)
			}
		})
	}
	for _, c := range []struct{ rule, raw string }{{"revision", `{"references":{"reference_asset_ids":"bad"}}`}, {"request", `{"reference_asset_ids":[42]}`}, {"card", `{"voice_asset_id":"../outside"}`}, {"operation", `{"unknown_receipt_shape":{"asset_id":"uncertain"}}`}, {"snapshot", `{"phases":[[{"table":"future_private_archive","values":{"asset_id":"unknown"}}]]}`}, {"request", `{"reference_asset_id":"first","reference_asset_id":"second"}`}, {"request", `{} {}`}} {
		if _, e := parseSourceValue(c.rule, []byte(c.raw)); e == nil {
			t.Fatal("unproven shape accepted", c.rule)
		}
	}
}

// This oracle compiles ONLY the named pure function ASTs from the checked-in
// frozen Source. It never imports the Source application or opens its stores.
func TestSourceBusinessPureSourceOracle(t *testing.T) {
	python, e := exec.LookPath("python3")
	if e != nil {
		t.Fatal("Python is required for the Source function oracle")
	}
	source, e := filepath.Abs("../../maintenance/reference-python/python/fpl_visual/workshop")
	if e != nil {
		t.Fatal(e)
	}
	script := `import ast,json,pathlib,re,sys
root=pathlib.Path(sys.argv[1]); scope={'re':re}
def load(path,names):
 tree=ast.parse((root/path).read_text()); nodes=[]
 for n in tree.body:
  if isinstance(n,(ast.FunctionDef,ast.AsyncFunctionDef)) and n.name in names: nodes.append(n)
  elif isinstance(n,ast.Assign) and any(isinstance(t,ast.Name) and t.id in names for t in n.targets):nodes.append(n)
 if len(nodes)!=len(names):raise ValueError('source function set changed')
 exec(compile(ast.Module(body=nodes,type_ignores=[]),str(path),'exec'),scope)
load(pathlib.Path('creative_assets.py'),{'MODEL_PATH','model_id','scene_model_assets'})
load(pathlib.Path('card_relations.py'),{'media_ids'})
load(pathlib.Path('outputs/input_revision.py'),{'input_asset_ids'})
load(pathlib.Path('input_versions.py'),{'reference_versions'})
load(pathlib.Path('canvas_asset_values.py'),{'reference_assets','existing_assets'})
print(json.dumps([sorted(scope[c['function']](c['value'])) for c in json.load(sys.stdin)]))
`
	cases := []struct {
		Function string `json:"function"`
		Value    any    `json:"value"`
		Rule     string `json:"-"`
	}{
		{"media_ids", map[string]any{"adopted_asset_id": "a", "voice_asset_id": "v", "parent_asset_id": "p", "candidate_asset_ids": []string{"c"}, "model_asset_key": "assets/project-models/aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa.glb"}, "card"},
		{"scene_model_assets", map[string]any{"objects": []any{map[string]any{"asset": map[string]any{"path": "assets/project-models/aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa.glb"}}, map[string]any{"asset": map[string]any{"path": "assets/project-models/AAAAAAAA-AAAA-AAAA-AAAA-AAAAAAAAAAAA.glb"}}}}, "previs"},
		{"input_asset_ids", map[string]any{"references": map[string]any{"reference_asset_ids": []string{"i"}, "audio_asset_ids": []string{"a"}, "first_frame_asset_id": "f", "design_references": []any{map[string]any{"asset_id": "d", "card_id": "card"}}}, "resolved_inputs": []any{map[string]any{"asset_id": "r", "output_id": "output"}}}, "revision"},
		{"existing_assets", []any{map[string]any{"kind": "image", "asset_id": "current", "generation_draft": map[string]any{"reference_asset_ids": []string{"active"}, "prompt_versions": []any{map[string]any{"references": map[string]any{"video_asset_ids": []string{"historical"}}}}}}}, "canvas"},
	}
	input, _ := json.Marshal(cases)
	cmd := exec.Command(python, "-I", "-c", script, source)
	cmd.Env = []string{"PATH=" + filepath.Dir(python), "PYTHONDONTWRITEBYTECODE=1"}
	cmd.Stdin = bytes.NewReader(input)
	raw, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("Source pure function oracle failed: %s", raw)
	}
	var expected [][]string
	if json.Unmarshal(raw, &expected) != nil || len(expected) != len(cases) {
		t.Fatal("invalid oracle output")
	}
	for i, c := range cases {
		b, _ := json.Marshal(c.Value)
		got := assetValues(t, c.Rule, string(b))
		if !reflect.DeepEqual(got, expected[i]) {
			t.Fatal("Source function mismatch", c.Function, got, expected[i])
		}
	}
}
