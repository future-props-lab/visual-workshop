//go:build nativecoreproof

package coregeneration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/future-props-lab/fpl-core/apphost"
	"github.com/future-props-lab/fpl-core/client"
)

// Explicit provider-CLI fixture only. Its Core is a real committed binary; the
// original scope and journal remain small test ports, not a claimed SQL adapter.
func TestUploadNativeCore(t *testing.T) {
	configFile := os.Getenv("FPL_UPLOAD_NATIVE_PROOF")
	if configFile == "" {
		t.Fatal("explicit isolated native Core proof configuration required")
	}
	raw, err := os.ReadFile(configFile)
	if err != nil {
		t.Fatal(err)
	}
	var config struct{ Origin, Credential, Code, Report string }
	if json.Unmarshal(raw, &config) != nil || config.Report == "" {
		t.Fatal("invalid private proof configuration")
	}
	sdk, err := client.New(config.Origin, ApplicationID, config.Credential)
	if err != nil {
		t.Fatal(err)
	}
	defer sdk.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	credentials, err := sdk.Exchange(ctx, config.Code)
	if err != nil {
		t.Fatal(err)
	}
	session, err := sdk.Introspect(ctx, credentials.Token)
	if err != nil {
		t.Fatal(err)
	}
	if session.Account.Role != "user" {
		t.Fatal("proof must use a real ordinary browser user")
	}
	data := bytes.Repeat([]byte{9, 8, 7, 6, 5}, (2<<20)/5+9)
	sum := sha256.Sum256(data)
	path := filepath.Join(t.TempDir(), "private-original")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	in := UploadInput{Owner: session.Account.ID, Project: "native-proof-project", Application: ApplicationID, AssetID: "native-proof-asset", Revision: 3, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(data)), Name: "中文 original.bin", MIME: "application/octet-stream", Authorization: apphost.JobAuthorization{AccountID: session.Account.ID, OwnerID: session.Account.ID, Role: session.Account.Role, SessionID: session.ID}}
	originals := &uploadOriginalFixture{path: path, fact: UploadOriginal{in.Owner, in.Project, in.AssetID, in.Revision, in.Bytes, in.Name, in.MIME}}
	journal := &uploadJournalFixture{rows: map[string]UploadRecord{}}
	u := &Uploads{Core: sdk, Authority: sdk, Originals: originals, Journal: journal}
	_, permit, err := u.Prepare(ctx, credentials.Token, in)
	if err != nil || permit == nil {
		t.Fatal("native admission", err)
	}
	result, err := u.UploadNew(ctx, credentials.Token, permit)
	if err != nil || result.Phase != "completed" || result.Resource == nil {
		t.Fatal("native upload", err)
	}
	var output bytes.Buffer
	if err := sdk.CopyResource(ctx, credentials.Token, *result.Resource, in.Bytes, &output); err != nil || !bytes.Equal(output.Bytes(), data) {
		t.Fatal("native original SHA mismatch", err)
	}
	_, again, err := u.Prepare(ctx, credentials.Token, in)
	if err != nil || again != nil {
		t.Fatal("native old intent minted permission", err)
	}
	observed, err := u.Observe(ctx, credentials.Token, in)
	if err != nil || observed.Resource == nil || *observed.Resource != *result.Resource {
		t.Fatal("native readonly receipt mismatch", err)
	}
	if err := sdk.Revoke(ctx, credentials.Token); err != nil {
		t.Fatal(err)
	}
	revoked, err := u.Observe(ctx, credentials.Token, in)
	if err == nil || revoked.Resource != nil {
		t.Fatal("native revoked browser read result")
	}
	report := map[string]any{"passed": true, "checks": 7, "role": "user", "bytes": len(data), "sha256": in.SHA256, "model_calls": 0, "journal": "in-memory-test-port", "originals": "provider-scoped-test-port", "core": "actual-native-public-http"}
	proof, _ := json.MarshalIndent(report, "", "  ")
	if err := os.WriteFile(config.Report, proof, 0600); err != nil {
		t.Fatal(err)
	}
}
