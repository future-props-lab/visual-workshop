package migration

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestSourceBusinessKeepsDeletedProjectDecisionsAsInertHistory(t *testing.T) {
	r := fixture(t, func(db *sql.DB) {
		for _, state := range []string{"preparing", "active", "aborted"} {
			execSQL(t, db, `INSERT INTO visual_workshop_projects(is_official,id,owner_user_id,title,kind,status,revision,created_at,updated_at) VALUES(0,?,'owner-a','Deleted','image','active',0,'2026','2026')`, "deleted-"+state)
			execSQL(t, db, `INSERT INTO visual_generation_decisions(id,owner_user_id,project_id,plan_sha256,state,source_path,source_assertion,updated_at)VALUES(?,'owner-a',?,?,?,?,?,'2026')`, "decision-"+state, "deleted-"+state, strings.Repeat("a", 64), state, "/old/authorization/route", "old source assertion")
			execSQL(t, db, `DELETE FROM visual_workshop_projects WHERE id=?`, "deleted-"+state)
		}
	})
	receipt, e := StageSourceBusiness(context.Background(), r)
	if e != nil {
		t.Fatal(e)
	}
	if receipt.State != "preserved_only" || receipt.Tables["visual_generation_decisions"] != 3 || receipt.DatabaseReferences.ArchivedDecisionHistory != 3 {
		t.Fatal("lost inert decisions", receipt)
	}
	for _, path := range []string{filepath.Join(r.StageRoot, "source.db"), filepath.Join(r.StageRoot, "visual", "service.db")} {
		db, e := openCheckedDB(context.Background(), path, true)
		if e != nil {
			t.Fatal(e)
		}
		var count int
		if e = db.QueryRow(`SELECT COUNT(*) FROM visual_generation_decisions WHERE owner_user_id='owner-a' AND source_path='/old/authorization/route' AND source_assertion='old source assertion' AND ((id='decision-active' AND state='active') OR (id='decision-preparing' AND state='preparing') OR (id='decision-aborted' AND state='aborted'))`).Scan(&count); e != nil || count != 3 {
			db.Close()
			t.Fatal("history rewritten", count, e)
		}
		db.Close()
	}
	if _, e = VerifySourceBusiness(context.Background(), r); e != nil {
		t.Fatal(e)
	}
}
func TestSourceBusinessDecisionForExistingForeignProjectStillRejected(t *testing.T) {
	r := fixture(t, func(db *sql.DB) {
		execSQL(t, db, `INSERT INTO visual_generation_decisions(id,owner_user_id,project_id,plan_sha256,state,source_path,source_assertion,updated_at)VALUES('wrong-owner','owner-a','project-b',?,'aborted','old','old','2026')`, strings.Repeat("a", 64))
	})
	if _, e := StageSourceBusiness(context.Background(), r); e == nil {
		t.Fatal("existing foreign project accepted")
	}
}
