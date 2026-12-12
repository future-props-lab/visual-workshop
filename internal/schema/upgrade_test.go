package schema

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

func TestExplicitUpgradeRetainsHistoricalRegistryAndAssetReceipts(t *testing.T) {
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := privatefile.JSON(filepath.Join(root, "go-owner.json"), map[string]any{"schema_version": 1, "application_id": "dsh-visual-workshop", "runtime": "go", "instance": "synthetic-upgrade"}); err != nil {
		t.Fatal(err)
	}
	var historical map[string][]sqlite.Migration
	if err := json.Unmarshal(legacy, &historical); err != nil {
		t.Fatal(err)
	}
	for name, migrations := range historical {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
		db, err := sqlite.Create(ctx, filepath.Join(root, name, "service.db"))
		if err != nil {
			t.Fatal(err)
		}
		if err := sqlite.Apply(ctx, db, name, migrations); err != nil {
			t.Fatal(err)
		}
		if name == "visual" {
			_, err = db.Exec(`INSERT INTO visual_certification_receipts(owner_user_id,id,fingerprint,result,audit_event_id,audit_proof,created_at)
                VALUES ('original-owner','prior','original-fingerprint','{"revision":1}','previous-event','historical-proof','2026-12-01')`)
			if err != nil {
				t.Fatal(err)
			}
		}
		if name == "assets" {
			_, err = db.Exec(`INSERT INTO asset_reference_receipts(id,owner_user_id,service_id,request_id,payload_sha256,result,created_at) VALUES('prior','original-owner','source-service','old-request','original-fingerprint','{"state":"unknown","extension":9007199254740993}','2026-12-01')`)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if db, err := Open(ctx, root, "assets"); err == nil {
		db.Close()
		t.Fatal("serve silently upgraded historical Assets")
	}
	if err := Upgrade(ctx, root); err != nil {
		t.Fatal(err)
	}
	if err := apphost.CheckBusinessUpgrade(root); err != nil {
		t.Fatal(err)
	}
	for name := range historical {
		db, err := Open(ctx, root, name)
		if err != nil {
			t.Fatal(name, err)
		}
		if name == "visual" {
			var proof string
			var events int
			err := db.QueryRow(`SELECT audit_proof, (SELECT count(*) FROM project_certification_events)
                FROM visual_certification_receipts WHERE owner_user_id='original-owner' AND id='prior'`).Scan(&proof, &events)
			if err != nil || proof != "historical-proof" || events != 0 {
				t.Fatal("upgrade changed or reissued historical certification", err)
			}
		}
		if name == "assets" {
			var owner, request, fingerprint, result string
			err := db.QueryRow("SELECT owner_user_id,request_id,payload_sha256,result FROM asset_reference_receipts WHERE id='prior'").Scan(&owner, &request, &fingerprint, &result)
			if err != nil || owner != "original-owner" || request != "old-request" || fingerprint != "original-fingerprint" || result != `{"state":"unknown","extension":9007199254740993}` {
				t.Fatal("source receipt changed", err)
			}
		}
		db.Close()
	}
	if err := Upgrade(ctx, root); err != nil {
		t.Fatal("repeated explicit upgrade", err)
	}
}
