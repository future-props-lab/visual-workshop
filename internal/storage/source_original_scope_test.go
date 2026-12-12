package storage

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/sourceassets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

func TestSourceOriginalVisualV1Scope(t *testing.T) {
	const visualKey = "f36fd7e0-da9d-53a7-ab7c-006bbcac3f1d"
	const coreKey = "1a285d88-24b5-57d5-afbe-02596a999523"
	_, _, db := fixtureAssets(t)
	store := NewSourceOriginalBindings(db)
	input := sourceOriginalInputIDs("e26a9842-ab52-4ced-b101-de1530204f00")
	b := input.Items[0].Binding
	if _, err := store.ImportSourceOriginals(t.Context(), input, sourceOriginalChecks(db)); err != nil {
		t.Fatal(err)
	}
	var body string
	if err := db.QueryRow("SELECT result FROM asset_upload_receipts WHERE id=?", visualKey).Scan(&body); err != nil {
		t.Fatal(err)
	}
	reject := func(code string) {
		t.Helper()
		got, err := store.LookupSourceOriginal(t.Context(), b.Owner, b.AssetID)
		var problem *fault.Error
		if got != (sourceassets.Binding{}) || !errors.As(err, &problem) || problem.Code != code {
			t.Fatal("unexpected binding or failure", got, err)
		}
	}
	if _, err := db.Exec("UPDATE visual_assets SET revision=revision-1 WHERE id=?", b.AssetID); err != nil {
		t.Fatal(err)
	}
	reject("source_original_binding_conflict")
	if _, err := db.Exec("UPDATE visual_assets SET revision=revision+1 WHERE id=?", b.AssetID); err != nil {
		t.Fatal(err)
	}
	if got, err := store.LookupSourceOriginal(t.Context(), b.Owner, b.AssetID); err != nil || got != b {
		t.Fatal(got, err)
	}
	// Another valid Core application must still be refused under Visual's key.
	replace := func(key, raw string) {
		t.Helper()
		if _, err := db.Exec("UPDATE asset_upload_receipts SET id=?,result=?,fingerprint=? WHERE id=?", key, raw, fmt.Sprintf("%x", sha256.Sum256([]byte(raw))), visualKey); err != nil {
			t.Fatal(err)
		}
	}
	replace(visualKey, strings.Replace(body, "dsh-visual-workshop", "dsh-video-editor", 1))
	reject("source_original_binding_conflict")
	coreBody := strings.Replace(body, "visual-source-original-binding-v1", "fpl-source-original-binding-v1", 1)
	replace(visualKey, coreBody)
	reject("source_original_binding_conflict")
	// No fallback to a Core receipt for the same logical asset.
	replace(coreKey, coreBody)
	reject("not_found")
}
