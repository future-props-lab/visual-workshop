package storage

import (
	"context"
	"errors"
	"testing"

	pc "github.com/future-props-lab/fpl-core/packages/go/apphost/projectcertification"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

func certificationFixture(t *testing.T) (*Projects, pc.Command) {
	t.Helper()
	s := fixture(t)
	cmd := pc.Command{Kind: "visual", OwnerID: "legacy-owner", ActorID: "current-user", SessionID: "synthetic-session", RequestID: uuid.NewString(), IsOfficial: true, Refresh: func(context.Context) error { return nil }}
	created, err := (project.Service{Repository: s}).Create(t.Context(), cmd.OwnerID, "create", project.CreateInput{Title: "Example", Kind: "canvas"}, cmd.Refresh)
	if err != nil {
		t.Fatal(err)
	}
	cmd.ProjectID = created.ID
	return s, cmd
}

func checkCertificationState(t *testing.T, s *Projects, c pc.Command, revision int64, official bool) {
	t.Helper()
	current, err := s.Get(t.Context(), c.OwnerID, c.ProjectID)
	if err != nil || current.Revision != revision || current.Official != official {
		t.Fatal("project state", current, err)
	}
	var events int64
	err = s.db.QueryRow("SELECT count(*) FROM project_certification_events").Scan(&events)
	if err != nil || events != revision {
		t.Fatal("local events", events, err)
	}
	canvas, err := s.Canvas(t.Context(), c.OwnerID, c.ProjectID)
	if err != nil || canvas.Revision != 0 {
		t.Fatal("unrelated document changed", err)
	}
}

func TestCertificationRollsBackOnAuditFailureOrLateRevocation(t *testing.T) {
	s, cmd := certificationFixture(t)
	revoked := errors.New("revoked")
	calls := 0
	denied := cmd
	denied.Refresh = func(context.Context) error {
		calls++
		if calls >= 2 {
			return revoked
		}
		return nil
	}
	if _, err := s.CertifyProject(t.Context(), denied); !errors.Is(err, revoked) {
		t.Fatal("late revocation", err)
	}
	checkCertificationState(t, s, cmd, 0, false)
	if _, err := s.db.Exec(`CREATE TRIGGER fail_audit BEFORE INSERT ON project_certification_events BEGIN SELECT RAISE(ABORT,'audit offline'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CertifyProject(t.Context(), cmd); err == nil {
		t.Fatal("marker committed without audit")
	}
	checkCertificationState(t, s, cmd, 0, false)
	if _, err := s.db.Exec("DROP TRIGGER fail_audit"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CertifyProject(t.Context(), cmd); err != nil {
		t.Fatal("rolled-back request cannot retry", err)
	}
	checkCertificationState(t, s, cmd, 1, true)
}

func TestCertificationCompetingRequestAndStaleReceipt(t *testing.T) {
	s, cmd := certificationFixture(t)
	other := cmd
	other.RequestID = uuid.NewString()
	type outcome struct {
		command pc.Command
		err     error
	}
	results := make(chan outcome, 2)
	for _, c := range []pc.Command{cmd, other} {
		go func() { _, err := s.CertifyProject(t.Context(), c); results <- outcome{c, err} }()
	}
	winner, loser := <-results, <-results
	if winner.err != nil {
		winner, loser = loser, winner
	}
	var problem *fault.Error
	if winner.err != nil || !errors.As(loser.err, &problem) || problem.Code != "revision_conflict" {
		t.Fatal(winner.err, loser.err)
	}
	checkCertificationState(t, s, cmd, 1, true)
	same := cmd
	same.RequestID = uuid.NewString()
	same.ExpectedRevision = 1
	if _, err := s.CertifyProject(t.Context(), same); err != nil {
		t.Fatal("same state must still increment revision", err)
	}
	if _, err := s.CertifyProject(t.Context(), winner.command); !errors.As(err, &problem) || problem.Code != "revision_conflict" {
		t.Fatal("old receipt superseded by later revision", err)
	}
	checkCertificationState(t, s, cmd, 2, true)
}

func TestCertificationRollsBackWhenAuditInsertIsIgnored(t *testing.T) {
	s, cmd := certificationFixture(t)
	// SQLite can report a successful statement without actually inserting a row.
	if _, err := s.db.Exec(`CREATE TRIGGER ignore_event BEFORE INSERT ON project_certification_events BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	result, err := s.CertifyProject(t.Context(), cmd)
	var problem *fault.Error
	if !errors.As(err, &problem) || problem.Status != 503 || problem.Code != "project_certification_audit_failed" || result != (pc.Result{}) {
		t.Fatal("unrecorded change reported as committed", result, err)
	}
	checkCertificationState(t, s, cmd, 0, false)
}

func TestCertificationRejectsInconsistentReceiptOnReplay(t *testing.T) {
	for name, change := range map[string]string{
		"project":  "project_id='inconsistent'",
		"actor":    "actor_account_id='different-account'",
		"kind":     "kind='galgame'",
		"marker":   "after_official=0",
		"revision": "expected_revision=1, result_revision=2",
	} {
		t.Run(name, func(t *testing.T) {
			s, cmd := certificationFixture(t)
			if _, err := s.CertifyProject(t.Context(), cmd); err != nil {
				t.Fatal(err)
			}
			// Keep the request fingerprint intact but make its event inconsistent.
			if _, err := s.db.Exec("UPDATE project_certification_events SET "+change+" WHERE request_id=?", cmd.RequestID); err != nil {
				t.Fatal(err)
			}
			result, err := s.CertifyProject(t.Context(), cmd)
			var problem *fault.Error
			if !errors.As(err, &problem) || problem.Status != 503 || problem.Code != "project_certification_receipt_invalid" || result != (pc.Result{}) {
				t.Fatal("unexpected replay result", result, err)
			}
			checkCertificationState(t, s, cmd, 1, true)
		})
	}
}
