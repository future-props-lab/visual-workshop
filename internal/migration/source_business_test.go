package migration

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/schema"
)

func fixture(t *testing.T, mutate func(*sql.DB)) SourceBusinessRequest {
	t.Helper()
	base, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	os.Chmod(base, 0700)
	root := filepath.Join(base, "frozen")
	path := filepath.Join(root, SourceBusinessPath)
	if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		t.Fatal(e)
	}
	db, e := sqlite.Create(context.Background(), path)
	if e != nil {
		t.Fatal(e)
	}
	if e = sqlite.Apply(context.Background(), db, "visual", schema.Registries()["visual"][:sourceLedgerLength]); e != nil {
		t.Fatal(e)
	}
	for _, pair := range [][2]string{{"project-a", "owner-a"}, {"project-b", "owner-b"}} {
		if _, e = db.Exec(`INSERT INTO visual_workshop_projects(is_official,id,owner_user_id,title,kind,status,revision,created_at,updated_at) VALUES(0,?,?,'private title','image','active',1,'2026','2026')`, pair[0], pair[1]); e != nil {
			t.Fatal(e)
		}
		nodes := `[{"kind":"image","asset_id":"current-` + pair[1] + `","generation_draft":{"reference_asset_ids":["active-` + pair[1] + `"],"prompt_versions":[{"references":{"reference_asset_ids":["historical-` + pair[1] + `"]}}]}}]`
		if _, e = db.Exec(`INSERT INTO visual_canvas_documents(project_id,nodes,edges,categories,revision,updated_at)VALUES(?,?,'[]','[]',1,'2026')`, pair[0], nodes); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = db.Exec(`CREATE TABLE future_private_archive(id TEXT PRIMARY KEY,value BLOB); INSERT INTO future_private_archive VALUES('original',X'0001FF')`); e != nil {
		t.Fatal(e)
	}
	if mutate != nil {
		mutate(db)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	os.Chmod(path, 0400)
	ev, e := fileHash(context.Background(), path)
	if e != nil {
		t.Fatal(e)
	}
	manifest := filepath.Join(base, "manifest.json")
	writeManifest(t, manifest, ev)
	me, e := fileHash(context.Background(), manifest)
	if e != nil {
		t.Fatal(e)
	}
	return SourceBusinessRequest{SnapshotRoot: root, Manifest: me, Database: ev, SourceRevision: SourceBusinessRevision, BundleID: me.SHA256, TargetInstanceID: "target-one", StageRoot: filepath.Join(base, "stage")}
}
func writeManifest(t *testing.T, path string, ev FileEvidence) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"files": map[string]any{SourceBusinessPath: map[string]any{"bytes": ev.Bytes, "sha256": ev.SHA256, "mode": 384}}, "symlinks": map[string]string{}})
	if e := os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
}
func execSQL(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, e := db.Exec(q, args...); e != nil {
		t.Fatal(e)
	}
}
func TestSourceBusinessPreservesUpgradesAndRestarts(t *testing.T) {
	r := fixture(t, nil)
	ctx := context.Background()
	sourceBefore, e := os.ReadFile(r.Database.Path)
	if e != nil {
		t.Fatal(e)
	}
	plan, e := PlanSourceBusiness(ctx, r)
	if e != nil || plan.ReferenceComplete {
		t.Fatal(plan, e)
	}
	receipt, e := StageSourceBusiness(ctx, r)
	if e != nil {
		t.Fatal(e)
	}
	if receipt.State != "preserved_only" || receipt.Plan.ReferenceComplete || receipt.Tables["future_private_archive"] != 1 || receipt.Tables["visual_workshop_projects"] != 2 {
		t.Fatal("incorrect receipt")
	}
	for _, path := range []string{"intent.json", "receipt.json", "source.db", "visual/service.db"} {
		s, e := os.Stat(filepath.Join(r.StageRoot, path))
		if e != nil || s.Mode().Perm() != 0600 {
			t.Fatal("private mode", path, e)
		}
	}
	for i := 0; i < 2; i++ {
		again, e := StageSourceBusiness(ctx, r)
		if e != nil || !reflect.DeepEqual(receipt, again) {
			t.Fatal("restart lookup", e)
		}
	}
	after, _ := os.ReadFile(r.Database.Path)
	if !reflect.DeepEqual(sourceBefore, after) {
		t.Fatal("source changed")
	}
	db, e := openCheckedDB(ctx, filepath.Join(r.StageRoot, "visual/service.db"), true)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if sqlite.Check(ctx, db, "visual", schema.Registries()["visual"]) != nil {
		t.Fatal("not upgraded")
	}
	var raw []byte
	if db.QueryRow(`SELECT value FROM future_private_archive WHERE id='original'`).Scan(&raw) != nil || !reflect.DeepEqual(raw, []byte{0, 1, 255}) {
		t.Fatal("unknown table lost")
	}
}
func TestSourceBusinessSelectorsDoNotCrossOwnersAndRetainHistory(t *testing.T) {
	r := fixture(t, nil)
	ctx := context.Background()
	if _, e := StageSourceBusiness(ctx, r); e != nil {
		t.Fatal(e)
	}
	for _, owner := range []string{"owner-a", "owner-b", "missing"} {
		refs := map[string]bool{}
		coverage, e := SelectSourceBusiness(ctx, r, owner, func(s BusinessSelector) error {
			if s.OwnerID != owner || strings.Contains(s.AssetID, "owner-") && !strings.HasSuffix(s.AssetID, owner) {
				t.Fatal("cross owner")
			}
			if s.AssetID != "" {
				refs[s.AssetID] = true
			}
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
		if !coverage.ReferenceComplete || len(coverage.Uncovered) != 0 || !reflect.DeepEqual(coverage.UnknownTables, []string{"future_private_archive"}) {
			t.Fatal("incomplete falsely certified")
		}
		if owner == "missing" {
			if len(refs) != 0 {
				t.Fatal("missing owner leaked")
			}
		} else {
			for _, prefix := range []string{"current-", "active-", "historical-"} {
				if !refs[prefix+owner] {
					t.Fatal("historical reference lost")
				}
			}
		}
	}
}
func TestSourceBusinessRejectsInvalidEvidence(t *testing.T) {
	cases := map[string]func(*SourceBusinessRequest){
		"manifest digest": func(r *SourceBusinessRequest) {
			r.Manifest.SHA256 = strings.Repeat("a", 64)
			r.BundleID = r.Manifest.SHA256
		},
		"db digest": func(r *SourceBusinessRequest) { r.Database.SHA256 = strings.Repeat("a", 64) },
		"db size":   func(r *SourceBusinessRequest) { r.Database.Bytes++ },
		"revision":  func(r *SourceBusinessRequest) { r.SourceRevision = "changed" },
		"path alias": func(r *SourceBusinessRequest) {
			r.Database.Path = filepath.Join(filepath.Dir(r.Database.Path), "other.db")
		},
		"wal":     func(r *SourceBusinessRequest) { os.WriteFile(r.Database.Path+"-wal", []byte("pending"), 0600) },
		"journal": func(r *SourceBusinessRequest) { os.WriteFile(r.Database.Path+"-journal", []byte("pending"), 0600) },
		"symlink": func(r *SourceBusinessRequest) {
			old := r.Database.Path + ".original"
			os.Rename(r.Database.Path, old)
			os.Symlink(old, r.Database.Path)
		},
		"manifest associated mismatch": func(r *SourceBusinessRequest) {
			v := r.Database
			v.Bytes++
			writeManifest(t, r.Manifest.Path, v)
			ev, e := fileHash(context.Background(), r.Manifest.Path)
			if e != nil {
				t.Fatal(e)
			}
			r.Manifest = ev
			r.BundleID = ev.SHA256
		},
		"duplicate manifest": func(r *SourceBusinessRequest) {
			b := []byte(`{"files":{},"files":{},"symlinks":{}}`)
			os.WriteFile(r.Manifest.Path, b, 0600)
			h := sha256.Sum256(b)
			r.Manifest.Bytes = int64(len(b))
			r.Manifest.SHA256 = hex.EncodeToString(h[:])
			r.BundleID = r.Manifest.SHA256
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			r := fixture(t, nil)
			change(&r)
			if _, e := StageSourceBusiness(context.Background(), r); e == nil {
				t.Fatal("invalid source accepted")
			}
			if _, e := os.Stat(r.StageRoot); !os.IsNotExist(e) && name != "wal" && name != "journal" && name != "symlink" {
				t.Fatal("unverified manifest allocated target")
			}
		})
	}
}
func TestSourceBusinessBadLedgerSchemaOwnershipAndIntegrity(t *testing.T) {
	cases := map[string]func(*testing.T, *sql.DB){
		"ledger": func(t *testing.T, db *sql.DB) {
			execSQL(t, db, `UPDATE _fpl_service_schema SET checksum='changed' WHERE position=0`)
		},
		"dropped table": func(t *testing.T, db *sql.DB) { execSQL(t, db, `DROP TABLE visual_certification_receipts`) },
		"extra column": func(t *testing.T, db *sql.DB) {
			execSQL(t, db, `ALTER TABLE visual_workshop_projects ADD COLUMN accidental TEXT`)
		},
		"cross owner": func(t *testing.T, db *sql.DB) {
			execSQL(t, db, `INSERT INTO visual_acceptance_standards(project_id,owner_user_id,draft,published_version,required,revision)VALUES('project-a','owner-b','{}',0,0,1)`)
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			r := fixture(t, func(db *sql.DB) { mutate(t, db) })
			if _, e := StageSourceBusiness(context.Background(), r); e == nil {
				t.Fatal("damaged source accepted")
			}
			if _, e := os.Stat(filepath.Join(r.StageRoot, "intent.json")); e != nil {
				t.Fatal("failure evidence lost")
			}
			if _, e := StageSourceBusiness(context.Background(), r); e == nil {
				t.Fatal("partial adopted")
			}
		})
	}
	t.Run("corrupt approved bytes", func(t *testing.T) {
		r := fixture(t, nil)
		os.Chmod(r.Database.Path, 0600)
		f, e := os.OpenFile(r.Database.Path, os.O_WRONLY, 0)
		if e != nil {
			t.Fatal(e)
		}
		f.WriteAt([]byte("broken"), 0)
		f.Close()
		ev, e := fileHash(context.Background(), r.Database.Path)
		if e != nil {
			t.Fatal(e)
		}
		r.Database = ev
		writeManifest(t, r.Manifest.Path, ev)
		r.Manifest, _ = fileHash(context.Background(), r.Manifest.Path)
		r.BundleID = r.Manifest.SHA256
		if _, e = StageSourceBusiness(context.Background(), r); e == nil {
			t.Fatal("corrupt database accepted")
		}
	})
}
func TestSourceBusinessUnknownTargetsAndMissingCommitNeverAdopt(t *testing.T) {
	for _, mode := range []string{"empty", "unknown", "missing receipt", "changed bytes", "wrong instance", "wrong bundle", "extra target file"} {
		t.Run(mode, func(t *testing.T) {
			r := fixture(t, nil)
			ctx := context.Background()
			if mode == "empty" || mode == "unknown" {
				os.Mkdir(r.StageRoot, 0700)
				if mode == "unknown" {
					os.WriteFile(filepath.Join(r.StageRoot, "unknown"), []byte("keep"), 0600)
				}
			} else {
				if _, e := StageSourceBusiness(ctx, r); e != nil {
					t.Fatal(e)
				}
				switch mode {
				case "missing receipt":
					os.Rename(filepath.Join(r.StageRoot, "receipt.json"), filepath.Join(r.StageRoot, "receipt.unconfirmed"))
				case "changed bytes":
					f, e := os.OpenFile(filepath.Join(r.StageRoot, "visual/service.db"), os.O_WRONLY, 0)
					if e != nil {
						t.Fatal(e)
					}
					f.WriteAt([]byte{0}, 0)
					f.Close()
				case "wrong instance":
					r.TargetInstanceID = "different"
				case "wrong bundle":
					r.BundleID = strings.Repeat("a", 64)
				case "extra target file":
					os.WriteFile(filepath.Join(r.StageRoot, "visual/unknown"), []byte("keep"), 0600)
				}
			}
			if _, e := StageSourceBusiness(ctx, r); e == nil {
				t.Fatal("unknown target adopted")
			}
			if _, e := os.Stat(r.StageRoot); e != nil {
				t.Fatal("evidence deleted")
			}
		})
	}
}
func TestSourceBusinessCancellationPathSwapAndConcurrentReservation(t *testing.T) {
	t.Run("cancelled", func(t *testing.T) {
		r := fixture(t, nil)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, e := StageSourceBusiness(ctx, r); !errors.Is(e, context.Canceled) {
			t.Fatal(e)
		}
		if _, e := os.Stat(r.StageRoot); !os.IsNotExist(e) {
			t.Fatal("cancel created target")
		}
	})
	t.Run("held path swapped", func(t *testing.T) {
		r := fixture(t, nil)
		h, e := openSource(r.Database, true)
		if e != nil {
			t.Fatal(e)
		}
		defer h.f.Close()
		os.Rename(r.Database.Path, r.Database.Path+".original")
		b, _ := os.ReadFile(r.Database.Path + ".original")
		os.WriteFile(r.Database.Path, b, 0400)
		if h.check() == nil {
			t.Fatal("replacement accepted")
		}
	})
	t.Run("concurrent", func(t *testing.T) {
		r := fixture(t, nil)
		var wg sync.WaitGroup
		errs := make(chan error, 8)
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); _, e := StageSourceBusiness(context.Background(), r); errs <- e }()
		}
		wg.Wait()
		close(errs)
		success := 0
		for e := range errs {
			if e == nil {
				success++
			}
		}
		if success < 1 {
			t.Fatal("no successful reservation")
		}
		if _, e := VerifySourceBusiness(context.Background(), r); e != nil {
			t.Fatal(e)
		}
	})
}

type mutationWriter struct {
	apply func()
	once  sync.Once
}

func (w *mutationWriter) Write(p []byte) (int, error) { w.once.Do(w.apply); return len(p), nil }
func TestSourceBusinessHeldReadRejectsMidCopyChanges(t *testing.T) {
	for _, kind := range []string{"cancel", "late wal", "same inode write"} {
		t.Run(kind, func(t *testing.T) {
			r := fixture(t, nil)
			h, e := openSource(r.Database, true)
			if e != nil {
				t.Fatal(e)
			}
			defer h.f.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			w := &mutationWriter{apply: func() {
				switch kind {
				case "cancel":
					cancel()
				case "late wal":
					os.WriteFile(r.Database.Path+"-wal", []byte("pending"), 0600)
				case "same inode write":
					os.Chmod(r.Database.Path, 0600)
					f, e := os.OpenFile(r.Database.Path, os.O_WRONLY, 0)
					if e != nil {
						t.Fatal(e)
					}
					f.WriteAt([]byte{0}, 24)
					f.Close()
					os.Chtimes(r.Database.Path, h.info.ModTime(), h.info.ModTime())
					os.Chmod(r.Database.Path, 0400)
				}
			}}
			if e = h.copy(ctx, w, r.Database); e == nil {
				t.Fatal("mid-copy change accepted")
			}
		})
	}
}
func TestSourceBusinessReceiptTamperingAndSymlinkedTargets(t *testing.T) {
	for _, kind := range []string{"receipt unknown field", "receipt omitted table", "target link", "stage ancestor link"} {
		t.Run(kind, func(t *testing.T) {
			r := fixture(t, nil)
			if _, e := StageSourceBusiness(context.Background(), r); e != nil {
				t.Fatal(e)
			}
			switch kind {
			case "receipt unknown field", "receipt omitted table":
				p := filepath.Join(r.StageRoot, "receipt.json")
				b, _ := os.ReadFile(p)
				var v map[string]any
				json.Unmarshal(b, &v)
				if kind == "receipt unknown field" {
					v["complete"] = true
				} else {
					delete(v["tables"].(map[string]any), "future_private_archive")
				}
				b, _ = json.Marshal(v)
				os.WriteFile(p, b, 0600)
			case "target link":
				p := filepath.Join(r.StageRoot, "visual/service.db")
				os.Rename(p, p+".original")
				os.Symlink(p+".original", p)
			case "stage ancestor link":
				old := r.StageRoot + ".original"
				os.Rename(r.StageRoot, old)
				os.Symlink(old, r.StageRoot)
			}
			if _, e := VerifySourceBusiness(context.Background(), r); e == nil {
				t.Fatal("tampered target verified")
			}
		})
	}
}
