// Seed through the provider's Go writers, only while an isolated root is stopped.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assetapi"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/lifecycle"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/future-props-lab/visual-workshop/internal/schema"
	"github.com/future-props-lab/visual-workshop/internal/storage"
	"github.com/google/uuid"
)

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func digest(v []byte) string { h := sha256.Sum256(v); return hex.EncodeToString(h[:]) }
func audit(ctx context.Context, root, owner string) any {
	db, e := sqlite.Open(ctx, filepath.Join(root, "visual", "service.db"), true)
	must(e)
	defer db.Close()
	tables := map[string]string{
		"cards":        `SELECT id,project_id,revision,CAST(data AS TEXT),CAST(media_projects AS TEXT) FROM visual_asset_cards WHERE owner_user_id=? ORDER BY id`,
		"tasks":        `SELECT id,status,revision,CAST(request_payload AS TEXT),CAST(input_revision AS TEXT),result_asset_id FROM visual_generation_tasks WHERE owner_user_id=? ORDER BY id`,
		"cleanups":     `SELECT request_id,fingerprint,CAST(deleted_card_ids AS TEXT),CAST(changed_cards AS TEXT),CAST(detached_documents AS TEXT),CAST(reference_request_ids AS TEXT) FROM visual_card_cleanups WHERE owner_user_id=? ORDER BY request_id`,
		"cleanupFiles": `SELECT request_id,asset_id,revision,status,CAST(data AS TEXT) FROM visual_card_cleanup_files WHERE owner_user_id=? ORDER BY request_id,asset_id`,
	}
	for name, cols := range map[string]string{"visual_canvas_documents": "d.project_id,d.revision,CAST(d.project_card_ids AS TEXT),CAST(d.nodes AS TEXT),CAST(d.edges AS TEXT)", "visual_scripts": "d.project_id,d.revision,CAST(d.episodes AS TEXT)", "visual_project_settings": "d.id,d.project_id,d.revision,d.card_id,d.design,d.title", "visual_storyboards": "d.project_id,d.revision,CAST(d.shots AS TEXT)", "visual_creation_links": "d.project_id,d.revision,CAST(d.scenes AS TEXT),CAST(d.objects AS TEXT)", "visual_previs_scenes": "d.id,d.project_id,d.revision,CAST(d.document AS TEXT)"} {
		tables[name] = "SELECT " + cols + " FROM " + name + " d JOIN visual_workshop_projects p ON p.id=d.project_id WHERE p.owner_user_id=? ORDER BY 1"
	}
	out := map[string]any{}
	for name, q := range tables {
		rows, e := db.QueryContext(ctx, q, owner)
		must(e)
		cols, e := rows.Columns()
		must(e)
		data := [][]any{}
		for rows.Next() {
			v := make([]any, len(cols))
			dest := make([]any, len(v))
			for i := range v {
				dest[i] = &v[i]
			}
			must(rows.Scan(dest...))
			for i, x := range v {
				if b, ok := x.([]byte); ok {
					v[i] = string(b)
				}
			}
			data = append(data, v)
		}
		must(rows.Err())
		rows.Close()
		b, e := json.Marshal(data)
		must(e)
		out[name] = map[string]any{"count": len(data), "sha256": digest(b)}
	}
	return out
}
func main() {
	root := flag.String("root", "", "stopped isolated application root")
	owner := flag.String("owner", "", "account")
	readonly := flag.Bool("audit-only", false, "read-only owned business rows")
	flag.Parse()
	if *root == "" || *owner == "" {
		panic("explicit root/account required")
	}
	ctx := context.Background()
	canonical, e := filepath.EvalSymlinks(*root)
	must(e)
	if canonical != *root {
		panic("canonical root required")
	}
	if *readonly {
		must(json.NewEncoder(os.Stdout).Encode(audit(ctx, *root, *owner)))
		return
	}
	cwd, e := os.Getwd()
	must(e)
	allowed, e := filepath.EvalSymlinks(filepath.Join(cwd, ".local", "card-deletion-browser"))
	must(e)
	rel, e := filepath.Rel(allowed, *root)
	must(e)
	if rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		panic("only this test's isolated roots may be seeded")
	}
	lock, e := lifecycle.Acquire(*root)
	must(e)
	defer lock.Close()
	db, e := schema.Open(ctx, *root, "visual")
	must(e)
	defer db.Close()
	var count int
	must(db.QueryRow(`SELECT count(*) FROM visual_asset_cards`).Scan(&count))
	if count != 0 {
		panic("empty test account required")
	}
	fdb, e := schema.Open(ctx, *root, "assets")
	must(e)
	defer fdb.Close()
	policy := project.ReferencePolicy{}
	files, e := assets.New(ctx, fdb, filepath.Join(*root, "assets"), assets.PolicyDeclaration{Service: "visual", Policy: policy})
	must(e)
	refs, e := retention.NewWithPolicy(db, files, "visual_canvas_reference_mutations", "visual", policy)
	must(e)
	s := storage.NewProjects(db, refs)
	s.CardFiles = files
	fresh := func(context.Context) error { return nil }
	p, e := (project.Service{Repository: s}).Create(ctx, *owner, uuid.NewString(), project.CreateInput{Title: "删除流程隔离验收", Kind: "canvas"}, fresh)
	must(e)
	cards := map[string]any{}
	n := uint8(0)
	add := func(key, title string, parent, parentAsset *string) (string, string) {
		n++
		im := image.NewNRGBA(image.Rect(0, 0, 128, 128))
		for y := 0; y < 128; y++ {
			for x := 0; x < 128; x++ {
				im.SetNRGBA(x, y, color.NRGBA{R: n * 31, G: uint8(x), B: uint8(y), A: 255})
			}
		}
		var b bytes.Buffer
		must(png.Encode(&b, im))
		var a assets.File
		if key == "force" {
			a, e = (&storage.ProjectFiles{DB: fdb, Projects: s, Originals: files, StagingRoot: *root}).UploadProject(ctx, *owner, p.ID, assetapi.ProjectUpload{RequestID: uuid.NewString(), Filename: title + ".png", MIME: "image/png", Source: bytes.NewReader(b.Bytes()), ByteSize: int64(b.Len()), MaxBytes: 1 << 20}, fresh)
		} else {
			a, e = files.UploadLibrary(ctx, *owner, assets.Upload{RequestID: uuid.NewString(), Filename: title + ".png", MIME: "image/png", Data: b.Bytes(), MaxBytes: 1 << 20})
		}
		must(e)
		body, e := json.Marshal(map[string]any{"kind": "character", "title": title, "adopted_asset_id": a.ID, "candidate_asset_ids": []string{a.ID}, "parent_id": parent, "parent_asset_id": parentAsset})
		must(e)
		normalized, e := project.DecodeCardData(body)
		must(e)
		raw, e := s.CreateCard(ctx, *owner, p.ID, uuid.NewString(), normalized, fresh)
		must(e)
		var c map[string]any
		must(json.Unmarshal(raw, &c))
		id := c["id"].(string)
		cards[key] = map[string]any{"id": id, "asset": a.ID, "sha256": digest(b.Bytes()), "title": title}
		return id, a.ID
	}
	add("keep", "默认保留原件", nil, nil)
	add("remove", "明确删除原件", nil, nil)
	force, forceAsset := add("force", "待解除项目引用", nil, nil)
	parent, parentAsset := add("parent", "旧主卡", nil, nil)
	add("child", "保留变体", &parent, &parentAsset)
	missing, _ := add("unknown", "结果未明候选", nil, nil)
	add("uncertain", "失联后核对", nil, nil)
	add("stale", "预览过期卡片", nil, nil)
	// Use the real canvas writer so live image/history pins exist before unlinking.
	raw, e := json.Marshal(map[string]any{"expected_revision": 0, "project_card_ids": []string{force}, "nodes": []any{map[string]any{"id": "kept-node", "kind": "image", "title": "保留节点", "asset_id": forceAsset, "design_card_id": force, "design_card_revision": 0, "position": map[string]int{"x": 0, "y": 0}}, map[string]any{"id": "prose", "kind": "text", "title": "保留正文", "text": "正文中的ID保持原样：" + force, "position": map[string]int{"x": 300, "y": 0}}}, "edges": []any{}})
	must(e)
	input, e := project.DecodeCanvas(raw)
	must(e)
	_, e = s.PutCanvas(ctx, *owner, p.ID, input, fresh)
	must(e)
	// Missing evidence is deliberately retained as a blocker, never fabricated as a job.
	missingTask := uuid.NewString()
	v, e := json.Marshal([]string{missingTask})
	must(e)
	_, e = db.ExecContext(ctx, `UPDATE visual_asset_cards SET data=json_set(data,'$.candidate_task_ids',json(?)) WHERE id=?`, string(v), missing)
	must(e)
	archived := map[string]jsonio.Integer64{}
	for key, value := range cards {
		if key != "child" && key != "stale" {
			archived[value.(map[string]any)["id"].(string)] = 0
		}
	}
	_, e = s.ArchiveCards(ctx, *owner, project.CardArchiveInput{Archived: true, Expected: archived}, fresh)
	must(e)
	must(json.NewEncoder(os.Stdout).Encode(map[string]any{"project": p.ID, "cards": cards, "missingTask": missingTask}))
}
