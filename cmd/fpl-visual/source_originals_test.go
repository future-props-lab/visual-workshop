package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

func TestSourceOriginalAssemblyRequiresPreparedCacheAndActualPrincipal(t *testing.T) {
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sqlite.Create(ctx, filepath.Join(root, "assets.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = sqlite.Apply(ctx, db, "assets", assets.Migrations()); err != nil {
		t.Fatal(err)
	}
	files, err := assets.New(ctx, db, root)
	if err != nil {
		t.Fatal(err)
	}
	core, err := client.New("http://127.0.0.1:19310", "dsh-visual-workshop", strings.Repeat("s", 48))
	if err != nil {
		t.Fatal(err)
	}
	defer core.CloseIdleConnections()
	runtime := apphost.Runtime{Root: root, Core: core}
	plain, err := configureSourceOriginals(ctx, runtime, db, files)
	if err != nil || plain != files {
		t.Fatal("native store changed", err)
	}
	cache := filepath.Join(root, "source-original-cache")
	if _, err = os.Lstat(cache); !os.IsNotExist(err) {
		t.Fatal("startup created a cache")
	}
	upload, err := files.UploadLibrary(ctx, "owner", assets.Upload{RequestID: "synthetic-source", Filename: "source.txt", MIME: "text/plain", Data: []byte("source"), MaxBytes: 64})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE visual_assets SET storage_version=3 WHERE id=?`, upload.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = configureSourceOriginals(ctx, runtime, db, files); err == nil {
		t.Fatal("missing import cache accepted")
	}
	if _, err = os.Lstat(cache); !os.IsNotExist(err) {
		t.Fatal("missing cache silently initialized")
	}
	if err = os.Mkdir(cache, 0700); err != nil {
		t.Fatal(err)
	}
	configured, err := configureSourceOriginals(ctx, runtime, db, files)
	if err != nil {
		t.Fatal(err)
	}
	file, _, err := configured.Content(ctx, "owner", upload.ID)
	var denied *fault.Error
	if file != nil || !errors.As(err, &denied) || denied.Status != 401 {
		t.Fatal("resolver missing or borrowed a login", err)
	}
	if err = os.Chmod(cache, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err = configureSourceOriginals(ctx, runtime, db, files); err == nil {
		t.Fatal("public cache accepted")
	}
}
