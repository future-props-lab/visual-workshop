// Test fixture writer for an explicitly stopped, isolated application root.
// Audit mode is read-only and may inspect the actual provider's owned ledger.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/lifecycle"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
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
func digest(v any) string {
	raw, e := json.Marshal(v)
	must(e)
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}
func rows(ctx context.Context, db *sql.DB, query, owner string) [][]any {
	r, e := db.QueryContext(ctx, query, owner)
	must(e)
	defer r.Close()
	cols, e := r.Columns()
	must(e)
	out := [][]any{}
	for r.Next() {
		v := make([]any, len(cols))
		p := make([]any, len(v))
		for i := range v {
			p[i] = &v[i]
		}
		must(r.Scan(p...))
		for i, x := range v {
			if b, ok := x.([]byte); ok {
				v[i] = string(b)
			}
		}
		out = append(out, v)
	}
	must(r.Err())
	return out
}
func main() {
	root := flag.String("root", "", "application root")
	owner := flag.String("owner", "", "current account")
	audit := flag.Bool("audit-only", false, "read-only provider ledger audit")
	flag.Parse()
	if *owner == "" || *root == "" {
		panic("explicit account and root required")
	}
	ctx := context.Background()
	canonical, e := filepath.EvalSymlinks(*root)
	must(e)
	if canonical != *root {
		panic("canonical root required")
	}
	if *audit {
		db, e := sqlite.Open(ctx, filepath.Join(*root, "visual", "service.db"), true)
		must(e)
		defer db.Close()
		operations := rows(ctx, db, `SELECT request_id,fingerprint,CAST(deleted_card_ids AS TEXT),CAST(changed_cards AS TEXT),CAST(detached_documents AS TEXT),CAST(reference_request_ids AS TEXT) FROM visual_card_cleanups WHERE owner_user_id=? ORDER BY request_id`, *owner)
		files := rows(ctx, db, `SELECT request_id,asset_id,revision,status,CAST(data AS TEXT) FROM visual_card_cleanup_files WHERE owner_user_id=? ORDER BY request_id,asset_id`, *owner)
		pending, e := (&storage.CardCleanups{Projects: storage.NewProjects(db, nil)}).Pending(ctx, *owner)
		must(e)
		requests := make([]string, 0, len(operations))
		for _, operation := range operations {
			requests = append(requests, operation[0].(string))
		}
		must(json.NewEncoder(os.Stdout).Encode(map[string]any{"operations": len(operations), "files": len(files), "sha256": digest([]any{operations, files}), "pending": pending, "requests": requests}))
		return
	}
	// A copied/real account root can never be accidentally seeded by this helper.
	working, e := os.Getwd()
	must(e)
	allowed, e := filepath.EvalSymlinks(filepath.Join(working, ".local", "card-cleanup-browser"))
	must(e)
	rel, e := filepath.Rel(allowed, *root)
	must(e)
	if rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		panic("fixture root must be inside this test's isolated directory")
	}
	lock, e := lifecycle.Acquire(*root)
	must(e)
	defer lock.Close()
	db, e := schema.Open(ctx, *root, "visual")
	must(e)
	defer db.Close()
	fdb, e := schema.Open(ctx, *root, "assets")
	must(e)
	defer fdb.Close()
	var existing int
	must(db.QueryRowContext(ctx, `SELECT count(*) FROM visual_card_cleanups`).Scan(&existing))
	if existing != 0 {
		panic("fixture requires empty cleanup ledger")
	}
	files, e := assets.New(ctx, fdb, filepath.Join(*root, "assets"), assets.PolicyDeclaration{Service: "visual", Policy: project.ReferencePolicy{}})
	must(e)
	content := []byte("isolated cleanup original; no remote execution")
	upload := func() string {
		a, e := files.UploadLibrary(ctx, *owner, assets.Upload{RequestID: uuid.NewString(), Filename: "cleanup.txt", MIME: "text/plain", Data: content, MaxBytes: 1024})
		must(e)
		return a.ID
	}
	removable, protected, unknown := upload(), upload(), upload()
	pin, e := files.PrepareLibraryReferences(ctx, *owner, "thought", assets.ReferenceChange{RequestID: uuid.NewString(), Kind: "note", ResourceID: uuid.NewString(), Expected: -1, Assets: []string{protected}})
	must(e)
	_, e = files.CommitReferences(ctx, *owner, "thought", pin.IntentID, 0, false)
	must(e)
	request, waiting, foreign := uuid.NewString(), uuid.NewString(), uuid.NewString()
	add := func(account, id, refs string) {
		_, e := db.ExecContext(ctx, `INSERT INTO visual_card_cleanups(owner_user_id,request_id,fingerprint,deleted_card_ids,changed_cards,detached_documents,reference_request_ids) VALUES(?,?,'frozen-fixture','["deleted-test-card"]','[]','[]',?)`, account, id, refs)
		must(e)
	}
	add(*owner, request, `[]`)
	missing := uuid.NewString()
	encoded, e := json.Marshal([]string{missing})
	must(e)
	add(*owner, waiting, string(encoded))
	add(uuid.NewString(), foreign, `[]`)
	addFile := func(id, asset string, revision int, status string) {
		data, e := json.Marshal(map[string]any{"title": "保留的原清理文件", "byte_size": len(content), "media_kind": "text", "reason": ""})
		must(e)
		_, e = db.ExecContext(ctx, `INSERT INTO visual_card_cleanup_files(owner_user_id,request_id,asset_id,revision,status,data) VALUES(?,?,?,?,?,?)`, *owner, id, asset, revision, status, string(data))
		must(e)
	}
	addFile(request, removable, 0, "pending")
	addFile(request, protected, 0, "pending")
	addFile(request, uuid.NewString(), -1, "skipped")
	addFile(waiting, unknown, 0, "pending")
	hash := sha256.Sum256(content)
	must(json.NewEncoder(os.Stdout).Encode(map[string]any{"request": request, "waiting": waiting, "foreign": foreign, "removable": removable, "protected": protected, "unknown": unknown, "sha256": hex.EncodeToString(hash[:]), "missingReference": missing, "accountSHA256": digest(*owner)}))
	fmt.Fprint(os.Stderr, "Seeded only the stopped isolated cleanup fixture\n")
}
