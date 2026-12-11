package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"sync"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/visual-workshop/internal/coregeneration"
)

func generationOriginalFixture(t *testing.T) (*Projects, *assets.Store, *sql.DB, *GenerationOriginals, coregeneration.UploadInput, []byte) {
	t.Helper()
	s, files, db := fixtureAssets(t)
	p := createCanvasProject(t, s)
	picture := image.NewRGBA(image.Rect(0, 0, 3, 2))
	picture.SetRGBA(1, 1, color.RGBA{R: 12, G: 34, B: 56, A: 255})
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, picture); err != nil {
		t.Fatal(err)
	}
	data := buffer.Bytes()
	sum := sha256.Sum256(data)
	file, err := files.UploadLibrary(context.Background(), "owner", assets.Upload{RequestID: "generation-original", Filename: "原件.png", MIME: "image/png", Data: data, MaxBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO asset_visual_project_links(id,owner_user_id,project_id,asset_id,display_name,revision,created_at,updated_at) VALUES('generation-current','owner',?,?,'Linked',0,?,?)`, p.ID, file.ID, stamp(), stamp()); err != nil {
		t.Fatal(err)
	}
	in := coregeneration.UploadInput{Owner: "owner", Project: p.ID, Application: coregeneration.ApplicationID, AssetID: file.ID, Revision: file.Revision, SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(data)), Name: file.OriginalFilename, MIME: file.MIMEType, Authorization: apphost.JobAuthorization{AccountID: "owner", OwnerID: "owner", Role: "user", SessionID: "browser-session"}}
	return s, files, db, NewGenerationOriginals(s, files), in, data
}
func originalRowCount(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var count int
	if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}
func TestGenerationOriginalsReadActualCurrentLinkedFileWithoutMutatingReferences(t *testing.T) {
	_, _, db, originals, in, data := generationOriginalFixture(t)
	ctx := context.Background()
	tables := []string{"asset_reference_sets", "asset_reference_intents", "asset_prepared_pins", "asset_reference_pins"}
	before := map[string]int{}
	for _, table := range tables {
		before[table] = originalRowCount(t, db, table)
	}
	metadata, err := originals.Check(ctx, in)
	if err != nil || metadata.AssetID != in.AssetID || metadata.Project != in.Project || metadata.Revision != in.Revision {
		t.Fatal(metadata, err)
	}
	file, fact, err := originals.Open(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(file)
	file.Close()
	if err != nil || !bytes.Equal(body, data) || fact != metadata {
		t.Fatal("actual original mismatch", fact, err)
	}
	for _, table := range tables {
		if originalRowCount(t, db, table) != before[table] {
			t.Fatal("read mutated retained references", table)
		}
	}
	if _, err := db.Exec(`DELETE FROM asset_visual_project_links WHERE id='generation-current'`); err != nil {
		t.Fatal(err)
	}
	if _, err := originals.Check(ctx, in); err == nil {
		t.Fatal("unlinked ordinary library file accepted")
	}
	if file, _, err := originals.Open(ctx, in); err == nil || file != nil {
		if file != nil {
			file.Close()
		}
		t.Fatal("unlinked content returned")
	}
}
func TestGenerationOriginalsRequireExactFrozenMetadataAndOwnerProject(t *testing.T) {
	for _, field := range []string{"owner", "project", "revision", "name", "mime", "bytes", "foreign-app", "foreign-project", "foreign-link", "deleted-project", "deleted-file", "cancel"} {
		t.Run(field, func(t *testing.T) {
			projects, _, db, originals, in, _ := generationOriginalFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var err error
			switch field {
			case "owner":
				in.Owner = "other"
				in.Authorization.OwnerID = "other"
				in.Authorization.AccountID = "other"
			case "project":
				in.Project = "missing-project"
			case "revision":
				in.Revision++
			case "name":
				in.Name = "different.png"
			case "mime":
				in.MIME = "image/jpeg"
			case "bytes":
				in.Bytes++
			case "foreign-app":
				_, err = db.Exec(`UPDATE visual_assets SET video_editor_project_id=? WHERE id=?`, in.Project, in.AssetID)
			case "foreign-project":
				_, err = db.Exec(`UPDATE visual_assets SET project_id='foreign-project' WHERE id=?`, in.AssetID)
			case "foreign-link":
				_, err = db.Exec(`UPDATE asset_visual_project_links SET owner_user_id='other' WHERE id='generation-current'`)
			case "deleted-project":
				_, err = projects.db.Exec(`DELETE FROM visual_workshop_projects WHERE id=?`, in.Project)
			case "deleted-file":
				_, err = db.Exec(`DELETE FROM asset_visual_project_links WHERE id='generation-current'`)
				if err == nil {
					_, err = db.Exec(`DELETE FROM visual_assets WHERE id=?`, in.AssetID)
				}
			case "cancel":
				cancel()
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := originals.Check(ctx, in); err == nil {
				t.Fatal("invalid current scope accepted", field)
			}
			if file, metadata, err := originals.Open(ctx, in); err == nil || file != nil || metadata != (coregeneration.UploadOriginal{}) {
				if file != nil {
					file.Close()
				}
				t.Fatal("invalid content exposed", field, metadata, err)
			}
		})
	}
}
func TestGenerationOriginalsDoNotConvertAnActualHistoricalPinIntoReadAccess(t *testing.T) {
	_, files, db, originals, in, _ := generationOriginalFixture(t)
	ctx := context.Background()
	ids, carried := []string{in.AssetID}, []string{}
	c := assets.ReferenceChange{RequestID: "generation-history", Kind: "canvas", ResourceID: in.Project, Expected: 0, Assets: ids, MetadataAssets: &ids, CarriedAssets: &carried}
	prepared, err := files.PrepareLibraryReferences(ctx, "owner", "visual", c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := files.CommitReferences(ctx, "owner", "visual", prepared.IntentID, 1, false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM asset_visual_project_links WHERE id='generation-current'`); err != nil {
		t.Fatal(err)
	}
	if originalRowCount(t, db, "asset_reference_pins") != 1 {
		t.Fatal("actual historic pin missing")
	}
	if _, err := originals.Check(ctx, in); err == nil {
		t.Fatal("old canvas pin became generation read permission")
	}
}

type generationOriginalFaultReader struct {
	GenerationOriginalReader
	after func()
	held  *os.File
}

func (r *generationOriginalFaultReader) ContentSelectedOriginal(ctx context.Context, owner, service string, c assets.ReferenceChange, id string) (*os.File, assets.Description, error) {
	file, d, err := r.GenerationOriginalReader.ContentSelectedOriginal(ctx, owner, service, c, id)
	r.held = file
	if err == nil && r.after != nil {
		r.after()
	}
	return file, d, err
}
func TestGenerationOriginalsCloseHeldFDWhenProjectDisappearsAfterCoreRead(t *testing.T) {
	projects, files, _, _, in, _ := generationOriginalFixture(t)
	reader := &generationOriginalFaultReader{GenerationOriginalReader: files, after: func() {
		if _, err := projects.db.Exec(`DELETE FROM visual_workshop_projects WHERE id=?`, in.Project); err != nil {
			t.Fatal(err)
		}
	}}
	adapter := NewGenerationOriginals(projects, reader)
	if file, _, err := adapter.Open(context.Background(), in); err == nil || file != nil {
		if file != nil {
			file.Close()
		}
		t.Fatal("deleted project exposed Core FD")
	}
	if reader.held == nil {
		t.Fatal("did not reach actual Core original read")
	}
	if _, err := reader.held.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatal("failed post-project check leaked FD", err)
	}
}
func TestGenerationOriginalsConcurrentUnlinkEventuallyRejectsEveryNewRead(t *testing.T) {
	_, _, db, adapter, in, _ := generationOriginalFixture(t)
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			file, _, err := adapter.Open(context.Background(), in)
			if file != nil {
				file.Close()
				if err != nil {
					t.Error("failure leaked file")
				}
			}
		})
	}
	group.Go(func() {
		if _, err := db.Exec(`DELETE FROM asset_visual_project_links WHERE id='generation-current'`); err != nil {
			t.Error(err)
		}
	})
	group.Wait()
	for range 3 {
		if _, err := adapter.Check(context.Background(), in); err == nil {
			t.Fatal("settled unlink failed to revoke current scope")
		}
	}
}
