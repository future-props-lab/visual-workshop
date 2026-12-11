//go:build nativecoreproof

package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/visual-workshop/internal/coregeneration"
	"github.com/future-props-lab/visual-workshop/internal/project"
)

// This opt-in proof combines an actual provider-CLI Core with real Visual SQL,
// current Assets placement/link facts, real original FD and durable journal.
// It deliberately admits no generation task and never invokes a model.
func TestGenerationOriginalsNativeCore(t *testing.T) {
	path := os.Getenv("FPL_UPLOAD_NATIVE_PROOF")
	if path == "" {
		t.Fatal("explicit private native Core proof config required")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config struct{ Origin, Credential, Code, SecondCode, Report string }
	if json.Unmarshal(raw, &config) != nil || config.Report == "" {
		t.Fatal("invalid private config")
	}
	sdk, err := client.New(config.Origin, coregeneration.ApplicationID, config.Credential)
	if err != nil {
		t.Fatal(err)
	}
	defer sdk.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	credentials, err := sdk.Exchange(ctx, config.Code)
	if err != nil {
		t.Fatal(err)
	}
	session, err := sdk.Introspect(ctx, credentials.Token)
	if err != nil || session.Account.Role != "user" {
		t.Fatal("ordinary browser user required", err)
	}
	proof := apphost.JobAuthorization{AccountID: session.Account.ID, OwnerID: session.Account.ID, Role: session.Account.Role, SessionID: session.ID}
	s, files, db := fixtureAssets(t)
	p, err := (project.Service{Repository: s}).Create(ctx, session.Account.ID, "native-original-project", project.CreateInput{Title: "Native scoped originals", Kind: "canvas"}, func(ctx context.Context) error { return proof.Refresh(ctx, sdk, credentials.Token) })
	if err != nil {
		t.Fatal(err)
	}
	picture := image.NewNRGBA(image.Rect(0, 0, 700, 700))
	state := uint32(0x12345678)
	for i := 0; i < len(picture.Pix); i++ {
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		picture.Pix[i] = byte(state)
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}
	data := encoded.Bytes()
	if len(data) <= 1<<20 {
		t.Fatal("proof must cross a real chunk boundary")
	}
	sum := sha256.Sum256(data)
	file, err := files.UploadLibrary(ctx, session.Account.ID, assets.Upload{RequestID: "native-linked-original", Filename: "实际原件.png", MIME: "image/png", Data: data, MaxBytes: 4 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO asset_visual_project_links(id,owner_user_id,project_id,asset_id,display_name,revision,created_at,updated_at) VALUES('native-link',?,?,?,'Current linked original',0,?,?)`, session.Account.ID, p.ID, file.ID, stamp(), stamp()); err != nil {
		t.Fatal(err)
	}
	input := coregeneration.UploadInput{Owner: session.Account.ID, Project: p.ID, Application: coregeneration.ApplicationID, AssetID: file.ID, Revision: file.Revision, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(data)), Name: file.OriginalFilename, MIME: file.MIMEType, Authorization: proof}
	journal, err := NewGenerationUploadJournal(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	originals := NewGenerationOriginals(s, files)
	uploads := &coregeneration.Uploads{Core: sdk, Authority: sdk, Journal: journal, Originals: originals}
	_, permit, err := uploads.Prepare(ctx, credentials.Token, input)
	if err != nil || permit == nil {
		t.Fatal("real scoped admission", err)
	}
	uploaded, err := uploads.UploadNew(ctx, credentials.Token, permit)
	if err != nil || uploaded.Resource == nil || uploaded.Phase != "completed" {
		t.Fatal("real scoped upload", err)
	}
	var received bytes.Buffer
	if err := sdk.CopyResource(ctx, credentials.Token, *uploaded.Resource, input.Bytes, &received); err != nil || !bytes.Equal(received.Bytes(), data) {
		t.Fatal("real scoped download full SHA", err)
	}
	// Reopening the actual SQL journal retains facts but cannot reacquire rights.
	reopened, err := NewGenerationUploadJournal(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	afterRestart := &coregeneration.Uploads{Core: sdk, Authority: sdk, Journal: reopened, Originals: originals}
	if _, again, err := afterRestart.Prepare(ctx, credentials.Token, input); err != nil || again != nil {
		t.Fatal("SQL receipt recreated permit", err)
	}
	observed, err := afterRestart.Observe(ctx, credentials.Token, input)
	if err != nil || observed.Resource == nil || *observed.Resource != *uploaded.Resource {
		t.Fatal("SQL receipt readonly recovery", err)
	}
	// A fresh real SSO session gets its own record and reuses confirmed content.
	replacement, err := sdk.Exchange(ctx, config.SecondCode)
	if err != nil {
		t.Fatal(err)
	}
	replacementSession, err := sdk.Introspect(ctx, replacement.Token)
	if err != nil || replacementSession.ID == session.ID {
		t.Fatal("second browser session", err)
	}
	next := input
	next.Authorization.SessionID = replacementSession.ID
	_, freshPermit, err := afterRestart.Prepare(ctx, replacement.Token, next)
	if err != nil || freshPermit == nil {
		t.Fatal("second real SQL scope", err)
	}
	reused, err := afterRestart.UploadNew(ctx, replacement.Token, freshPermit)
	if err != nil || reused.Resource == nil || *reused.Resource != *uploaded.Resource {
		t.Fatal("new session content reuse", err)
	}
	if originalRowCount(t, s.db, "visual_native_generation_uploads") != 2 {
		t.Fatal("expected independent persisted session scopes")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM asset_visual_project_links WHERE id='native-link'`); err != nil {
		t.Fatal(err)
	}
	if _, err := originals.Check(ctx, input); err == nil {
		t.Fatal("actual unlink did not revoke source scope")
	}
	denied, err := afterRestart.Observe(ctx, credentials.Token, input)
	if err == nil || denied.Resource != nil {
		t.Fatal("actual unlink exposed cached Core resource")
	}
	private, err := journal.Read(ctx, input.Key())
	if err != nil || private.Resource == nil || *private.Resource != *uploaded.Resource {
		t.Fatal("unlink discarded confirmed private receipt", err)
	}
	if err := sdk.Revoke(ctx, credentials.Token); err != nil {
		t.Fatal(err)
	}
	if err := sdk.Revoke(ctx, replacement.Token); err != nil {
		t.Fatal(err)
	}
	result := map[string]any{"passed": true, "checks": 11, "role": "user", "bytes": len(data), "sha256": input.SHA256, "model_calls": 0, "journal": "actual-Visual-SQL-component", "originals": "actual-Assets-current-linked-original-and-project", "core": "actual-native-public-http", "business_http_or_generation": false}
	report, _ := json.MarshalIndent(result, "", "  ")
	if err := os.WriteFile(config.Report, report, 0600); err != nil {
		t.Fatal(err)
	}
}
