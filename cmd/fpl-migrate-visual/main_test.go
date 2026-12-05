package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestOfflineCLIRequiresPrivateExplicitEvidenceAndNeverReportsActivation(t *testing.T) {
	ctx := context.Background()
	for _, args := range [][]string{nil, {"serve"}, {"stage"}, {"verify", "--request", "relative.json"}, {"stage", "--request", "-"}, {"stage", "--unknown", "value"}} {
		out, e := perform(ctx, args)
		if e == nil || out.OK || out.Activated {
			t.Fatal("unapproved operation accepted", args, out)
		}
	}
	base, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	os.Chmod(base, 0700)
	leaf := filepath.Join(base, "request")
	os.Mkdir(leaf, 0700)
	path := filepath.Join(leaf, "approved.json")
	if e = os.WriteFile(path, []byte(`{"snapshot_root":"private","unknown":"secret-looking-value"}`), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = approved(path); e == nil {
		t.Fatal("unknown request field accepted")
	}
	in := request{SnapshotRoot: "explicit-source", TargetInstanceID: "explicit-instance", BundleID: "approved-bundle"}
	raw, _ := json.Marshal(in)
	os.WriteFile(path, raw, 0644)
	os.Chmod(path, 0644)
	if _, e = approved(path); e == nil {
		t.Fatal("public request admitted")
	}
	os.Chmod(path, 0600)
	got, e := approved(path)
	if e != nil || got.SnapshotRoot != in.SnapshotRoot || got.TargetInstanceID != in.TargetInstanceID || got.BundleID != in.BundleID {
		t.Fatal(got, e)
	}
	os.Remove(path)
	os.Symlink(filepath.Join(leaf, "missing"), path)
	if _, e = approved(path); e == nil {
		t.Fatal("linked request admitted")
	}
}
