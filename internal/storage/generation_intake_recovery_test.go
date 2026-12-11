package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/generation"
	"github.com/future-props-lab/visual-workshop/internal/generationinput"
	"strings"
	"sync"
	"testing"
)

func TestNativeGenerationOldPreparingCannotRestoreLiveAdmission(t *testing.T) {
	s, repo, plan, batch := intakeFixture(t, 1, false)
	if _, _, err := repo.Start(context.Background(), "request", plan, intakeActor(t, "session"), batch, intakeFresh); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewGenerationIntakes(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	stored, created, err := reopened.Start(context.Background(), "request", plan, intakeActor(t, "session"), batch, intakeFresh)
	if err != nil || created || stored.State != "preparing" {
		t.Fatal(err)
	}
	if _, err := reopened.PrepareRetention(context.Background(), plan, intakeFresh); err == nil {
		t.Fatal("durable row minted preparation")
	}
	if _, err := reopened.CommitPrepared(context.Background(), plan, map[string]protocol.Resource{}, batch, intakeFresh); err == nil {
		t.Fatal("old preparing executed")
	}
	if out, err := reopened.Observe(context.Background(), "owner", "request"); err == nil || len(out.Permits) != 0 {
		t.Fatal("preparing observed as active")
	}
	if countIntake(t, s, "dispatch") != 0 {
		t.Fatal("old plan dispatched")
	}
	if err := reopened.AbortPreparing(context.Background(), "owner", plan.ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Observe(context.Background(), "owner", "request"); err == nil {
		t.Fatal("aborted observed active")
	}
}
func TestNativeGenerationCommitUnknownRetainsPinAndCannotReissue(t *testing.T) {
	s, repo, plan, batch := intakeFixture(t, 1, false)
	repo.Start(context.Background(), "request", plan, intakeActor(t, "session"), batch, intakeFresh)
	cap, err := repo.PrepareRetention(context.Background(), plan, intakeFresh)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Exec(`CREATE TABLE intake_guard_parent(id TEXT PRIMARY KEY);CREATE TABLE intake_guard_child(id TEXT REFERENCES intake_guard_parent(id) DEFERRABLE INITIALLY DEFERRED);CREATE TRIGGER unknown_intake AFTER INSERT ON visual_generation_tasks BEGIN INSERT INTO intake_guard_child(id) VALUES('absent'); END;`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := repo.Commit(context.Background(), plan, map[string]protocol.Resource{}, batch, cap, intakeFresh)
	var unknown *sqlite.CommitError
	if !errors.As(err, &unknown) || len(out.Permits) != 0 {
		t.Fatal("commit uncertainty", err)
	}
	var state string
	if err := s.db.QueryRow(`SELECT state FROM visual_canvas_reference_mutations WHERE request_id=?`, cap.prepared.RequestID).Scan(&state); err != nil || state != "prepared" {
		t.Fatal("unknown aborted pin evidence", state, err)
	}
	if _, err := repo.CommitPrepared(context.Background(), plan, map[string]protocol.Resource{}, batch, intakeFresh); err == nil {
		t.Fatal("unknown commit recreated live issue")
	}
	if countIntake(t, s, "dispatch") != 0 {
		t.Fatal("failed local commit left dispatch")
	}
}
func TestNativeGenerationStartFailsOnSQLIgnoreAndActorRewrite(t *testing.T) {
	for _, mode := range []string{"ignore", "rewrite"} {
		t.Run(mode, func(t *testing.T) {
			s, repo, plan, batch := intakeFixture(t, 1, false)
			statement := `CREATE TRIGGER change_intake BEFORE INSERT ON visual_native_generation_intakes BEGIN SELECT RAISE(IGNORE); END`
			if mode == "rewrite" {
				statement = `CREATE TRIGGER change_intake AFTER INSERT ON visual_native_generation_intakes BEGIN UPDATE visual_native_generation_intakes SET actor_json=json_set(actor_json,'$.identity.session_id','changed') WHERE id=NEW.id; END`
			}
			if _, err := s.db.Exec(statement); err != nil {
				t.Fatal(err)
			}
			_, created, err := repo.Start(context.Background(), "request", plan, intakeActor(t, "session"), batch, intakeFresh)
			if err == nil || created || countIntake(t, s, "visual_native_generation_intakes") != 0 || countIntake(t, s, "visual_generation_decisions") != 0 {
				t.Fatal("malformed admission acknowledged", err)
			}
		})
	}
}
func TestNativeGenerationObserveReadsActiveWithoutOriginalOrPermit(t *testing.T) {
	s, repo, plan, batch := intakeFixture(t, 1, false)
	repo.Start(context.Background(), "request", plan, intakeActor(t, "session"), batch, intakeFresh)
	out, err := repo.CommitPrepared(context.Background(), plan, map[string]protocol.Resource{}, batch, intakeFresh)
	if err != nil || len(out.Permits) != 1 {
		t.Fatal(err)
	}
	reopened, err := NewGenerationIntakes(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	observed, err := reopened.Observe(context.Background(), "owner", "request")
	if err != nil || len(observed.Permits) != 0 || len(observed.Records) != 1 || !json.Valid(observed.Result) {
		t.Fatal(err)
	}
	if _, err := reopened.Observe(context.Background(), "other", "request"); err == nil {
		t.Fatal("foreign Observe")
	}
}
func TestNativeGenerationRetentionAndResourceMatchFrozenOriginals(t *testing.T) {
	s, files, db, originals, in, _ := generationOriginalFixture(t)
	repo, err := NewGenerationIntakes(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage(fmt.Sprintf(`{"kind":"image","model_id":"model","prompt":"Original","reference_asset_ids":[%q]}`, in.AssetID))
	request, _ := generationinput.Normalize(raw)
	snapshot, err := s.PrepareGenerationSnapshot(context.Background(), "owner", in.Project, raw, generationinput.DefaultRules())
	if err != nil {
		t.Fatal(err)
	}
	plan, err := generation.Build(in.Project, protocol.GenerationModel{ModelID: "model", ProviderID: "provider", ProviderKind: "volcengine_image", ProviderName: "Provider", ModelSlug: "model", ReferenceRules: protocol.GenerationReferenceRules{FrameConstraints: true}}, request, snapshot, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.Start(context.Background(), "unbound", plan, intakeActor(t, "session"), nil, intakeFresh); err == nil {
		t.Fatal("unfrozen originals admitted")
	}
	ids, _ := plan.References()
	frozen, err := originals.Freeze(context.Background(), "owner", in.Project, plan.ID(), ids, intakeFresh)
	if err != nil {
		t.Fatal(err)
	}
	plan, err = plan.BindOriginals(frozen)
	if err != nil {
		t.Fatal(err)
	}
	repo.Start(context.Background(), "request", plan, intakeActor(t, "session"), nil, intakeFresh)
	cap, err := repo.PrepareRetention(context.Background(), plan, intakeFresh)
	if err != nil {
		t.Fatal(err)
	}
	resources := map[string]protocol.Resource{in.AssetID: {ID: "core-original", ApplicationID: "dsh-visual-workshop", Name: in.Name, MIMEType: in.MIME, ByteSize: in.Bytes, SHA256: in.SHA256}}
	changed := resources[in.AssetID]
	changed.SHA256 = "bad"
	resources[in.AssetID] = changed
	if _, err := repo.Commit(context.Background(), plan, resources, nil, cap, intakeFresh); err == nil {
		t.Fatal("wrong original Core receipt accepted")
	}
	changed.SHA256 = in.SHA256
	resources[in.AssetID] = changed
	out, err := repo.Commit(context.Background(), plan, resources, nil, cap, intakeFresh)
	if err != nil || len(out.Permits) != 1 {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM asset_visual_project_links WHERE asset_id=?`, in.AssetID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Observe(context.Background(), "owner", "request"); err != nil {
		t.Fatal("replay reopens original", err)
	}
	_ = files
	var pins int
	if err := db.QueryRow(`SELECT count(*) FROM asset_reference_pins WHERE asset_id=?`, in.AssetID).Scan(&pins); err != nil || pins != 1 {
		t.Fatal("missing durable pin", pins, err)
	}
	// A different new plan cannot turn that historical pin into current read scope.
	if _, err := originals.Freeze(context.Background(), "owner", in.Project, "new-plan", ids, intakeFresh); err == nil {
		t.Fatal("borrowed old pin as current grant")
	}
}

func TestNativeGenerationConcurrentCommitIssuesOnlyOneBatch(t *testing.T) {
	s, repo, plan, batch := intakeFixture(t, 4, true)
	repo.Start(context.Background(), "request", plan, intakeActor(t, "session"), batch, intakeFresh)
	cap, err := repo.PrepareRetention(context.Background(), plan, intakeFresh)
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	results := make(chan generation.Admission, 8)
	for range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			out, err := repo.Commit(context.Background(), plan, map[string]protocol.Resource{}, batch, cap, intakeFresh)
			if err != nil {
				t.Error(err)
				return
			}
			results <- out
		}()
	}
	group.Wait()
	close(results)
	permits := 0
	for out := range results {
		permits += len(out.Permits)
	}
	if permits != 4 || countIntake(t, s, "visual_generation_tasks") != 4 {
		t.Fatal("concurrent batch duplicated", permits)
	}
}
func TestNativeGenerationDeliveryFailureRetainsKnownAdmissionAndOutbox(t *testing.T) {
	s, _, filesDB := fixtureAssets(t)
	p := createCanvasProject(t, s)
	repo, err := NewGenerationIntakes(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	plan := intakePlan(t, s, p.ID, 1, false, false)
	repo.Start(context.Background(), "request", plan, intakeActor(t, "session"), nil, intakeFresh)
	cap, err := repo.PrepareRetention(context.Background(), plan, intakeFresh)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := filesDB.Exec(`CREATE TRIGGER delivery_down BEFORE UPDATE ON asset_reference_intents WHEN NEW.state='committed' BEGIN SELECT RAISE(ABORT,'synthetic delivery unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	out, err := repo.Commit(context.Background(), plan, map[string]protocol.Resource{}, nil, cap, intakeFresh)
	if err == nil || len(out.Records) != 1 || len(out.Permits) != 0 || countIntake(t, s, "dispatch") != 1 {
		t.Fatal("lost committed admission", err)
	}
	var state string
	if err := s.db.QueryRow(`SELECT state FROM visual_canvas_reference_mutations WHERE request_id=?`, cap.prepared.RequestID).Scan(&state); err != nil || state != "commit" {
		t.Fatal("outbox lost", state, err)
	}
	if _, err := filesDB.Exec(`DROP TRIGGER delivery_down`); err != nil {
		t.Fatal(err)
	}
	if err := s.References.ResumePending(context.Background()); err != nil {
		t.Fatal(err)
	}
	observed, err := repo.Observe(context.Background(), "owner", "request")
	if err != nil || len(observed.Permits) != 0 {
		t.Fatal("delivery recovery reissued", err)
	}
}
func TestNativeGenerationStartAndReadAcceptPrivatePlanAboveTwoMiB(t *testing.T) {
	s, repo, base, _ := intakeFixture(t, 1, false)
	original, _ := base.Original()
	snapshot, err := s.PrepareGenerationSnapshot(context.Background(), "owner", base.Project(), original.Arguments, generationinput.DefaultRules())
	if err != nil {
		t.Fatal(err)
	}
	var revision map[string]json.RawMessage
	json.Unmarshal(snapshot.InputRevision, &revision)
	revision["native_archived_extension"], _ = json.Marshal(strings.Repeat("x", 3<<20))
	snapshot.InputRevision, _ = json.Marshal(revision)
	selection, _ := base.Selection()
	plan, err := generation.Build(base.Project(), selection, original, snapshot, 1)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := plan.PrivateJSON()
	if len(raw) <= 2<<20 || len(raw) > generation.MaxPrivatePlanBytes {
		t.Fatal("invalid size fixture", len(raw))
	}
	stored, new, err := repo.Start(context.Background(), "large", plan, intakeActor(t, "session"), nil, intakeFresh)
	if err != nil || !new || stored.Plan.Digest() != plan.Digest() {
		t.Fatal("large plan Start", err)
	}
	again, err := repo.Get(context.Background(), "owner", "large")
	if err != nil || again.Plan.Digest() != plan.Digest() {
		t.Fatal("large plan read", err)
	}
}
