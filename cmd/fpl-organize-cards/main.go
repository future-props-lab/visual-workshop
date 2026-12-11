// An explicit, stopped-root maintenance command; it never creates a new root.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/lifecycle"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/future-props-lab/visual-workshop/internal/schema"
	"github.com/future-props-lab/visual-workshop/internal/storage"
	"os"
	"path/filepath"
	"strings"
)

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func backup(ctx context.Context, db *sql.DB, path string) {
	if _, e := os.Stat(path); !os.IsNotExist(e) {
		panic("backup path must be new")
	}
	_, e := db.ExecContext(ctx, "VACUUM INTO '"+strings.ReplaceAll(path, "'", "''")+"'")
	must(e)
	must(os.Chmod(path, 0600))
}
func main() {
	root := flag.String("root", "", "existing, stopped application root")
	planPath := flag.String("plan", "", "reviewed JSON plan")
	backupRoot := flag.String("backup", "", "new private backup directory")
	apply := flag.Bool("apply", false, "apply the reviewed plan; default is validation only")
	flag.Parse()
	if *root == "" || *planPath == "" || (*apply && *backupRoot == "") {
		panic("explicit root, plan and (when applying) backup required")
	}
	canonical, e := filepath.EvalSymlinks(*root)
	must(e)
	if canonical != *root {
		panic("canonical root required")
	}
	for _, part := range []string{"visual", "assets"} {
		st, e := os.Stat(filepath.Join(*root, part, "service.db"))
		must(e)
		if !st.Mode().IsRegular() || st.Size() == 0 {
			panic("existing nonempty database required")
		}
	}
	lock, e := lifecycle.Acquire(*root)
	must(e)
	defer lock.Close()
	raw, e := os.ReadFile(*planPath)
	must(e)
	var p storage.CardOrganizationPlan
	must(json.Unmarshal(raw, &p))
	if len(p.Changes) == 0 {
		panic("empty plan")
	}
	ctx := context.Background()
	db, e := schema.Open(ctx, *root, "visual")
	must(e)
	defer db.Close()
	fdb, e := schema.Open(ctx, *root, "assets")
	must(e)
	defer fdb.Close()
	var owner string
	must(db.QueryRowContext(ctx, `SELECT owner_user_id FROM visual_asset_cards WHERE id=?`, p.Changes[0].ID).Scan(&owner))
	policy := project.ReferencePolicy{}
	files, e := assets.New(ctx, fdb, filepath.Join(*root, "assets"), assets.PolicyDeclaration{Service: "visual", Policy: policy})
	must(e)
	refs, e := retention.NewWithPolicy(db, files, "visual_canvas_reference_mutations", "visual", policy)
	must(e)
	s := storage.NewProjects(db, refs)
	s.CardFiles = files
	must(s.CheckCardOrganization(ctx, owner, p))
	if *apply {
		must(os.Mkdir(*backupRoot, 0700))
		backup(ctx, db, filepath.Join(*backupRoot, "visual.db"))
		backup(ctx, fdb, filepath.Join(*backupRoot, "assets.db"))
		must(os.WriteFile(filepath.Join(*backupRoot, "plan.json"), raw, 0600))
		must(s.OrganizeCards(ctx, owner, p))
	}
	fmt.Printf("{\"validated\":true,\"applied\":%t,\"changed_cards\":%d,\"merged_cards\":%d}\n", *apply, len(p.Changes), len(p.Merges))
}
