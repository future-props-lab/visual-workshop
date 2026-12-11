package migration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/visual-workshop/internal/schema"
)

// BusinessAssemblyReceipt is a stopped application checkpoint. Business-only
// assembly is not application publication, original access or job recovery.
type BusinessAssemblyReceipt struct {
	Version                                                                                          int `json:"version"`
	Application, Instance, AccountID, ManifestSHA256, SourceSHA256, TargetSHA256, EmptySHA256, State string
	TargetBytes, EmptyBytes                                                                          int64
}

const businessAssemblyRecord = "visual-source-business.json"

func assemblySame(a, b BusinessAssemblyReceipt) bool {
	a.State = ""
	b.State = ""
	rawA, _ := json.Marshal(a)
	rawB, _ := json.Marshal(b)
	return string(rawA) == string(rawB)
}
func emptyBusiness(ctx context.Context, root string) error {
	db, err := schema.Open(ctx, root, "visual")
	if err != nil {
		return err
	}
	defer db.Close()
	names, err := sourceTables(ctx, db)
	if err != nil {
		return err
	}
	for _, name := range names {
		var count int64
		if db.QueryRowContext(ctx, "SELECT count(*) FROM "+quote(name)).Scan(&count) != nil || count != 0 {
			return ErrSourceBusiness
		}
	}
	return nil
}
func assemblyCopy(ctx context.Context, source FileEvidence, destination string, check func(context.Context) error) error {
	f, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	return assemblyCopyInto(ctx, source, f, check)
}

func assemblyCopyInto(ctx context.Context, source FileEvidence, f *os.File, check func(context.Context) error) error {
	defer f.Close()
	held, err := openSource(source, true)
	if err != nil {
		return err
	}
	defer held.f.Close()
	err = held.copy(ctx, f, source)
	err = errors.Join(err, f.Sync(), f.Close())
	if err != nil {
		return err
	}
	if err = check(ctx); err != nil {
		return err
	}
	return syncDir(filepath.Dir(f.Name()))
}

// AssembleSourceBusiness installs the exact independently verified upgraded
// source into a paused, newly bound original-account installation. An existing
// nonempty database is never adopted or overwritten. The empty initialized DB
// is preserved before replacement. Interrupted retries reconcile both hashes.
func AssembleSourceBusiness(ctx context.Context, r SourceBusinessRequest, appRoot string) (result BusinessAssemblyReceipt, resultErr error) {
	preserved, err := VerifySourceBusiness(ctx, r)
	if err != nil {
		return result, err
	}
	err = apphost.WithPausedInstallation(ctx, appRoot, sourceBusinessProvider, func(bound apphost.PausedInstallation) error {
		expected := BusinessAssemblyReceipt{Version: 1, Application: sourceBusinessProvider, Instance: bound.Instance, AccountID: bound.AccountID, ManifestSHA256: r.BundleID, SourceSHA256: r.Database.SHA256, TargetSHA256: preserved.TargetSHA256, TargetBytes: preserved.TargetBytes, State: "preparing"}
		path := filepath.Join(appRoot, businessAssemblyRecord)
		prior, readErr := privatefile.Read(path, 16<<10)
		if readErr == nil {
			var actual BusinessAssemblyReceipt
			if decode(prior, &actual) != nil || (actual.State != "preparing" && actual.State != "business_staged") || !digest(actual.EmptySHA256) || actual.EmptyBytes <= 0 {
				return ErrSourceBusiness
			}
			expected.EmptySHA256, expected.EmptyBytes = actual.EmptySHA256, actual.EmptyBytes
			if !assemblySame(actual, expected) {
				return ErrSourceBusiness
			}
		} else if os.IsNotExist(readErr) {
			if err := emptyBusiness(ctx, appRoot); err != nil {
				return err
			}
			original, err := fileHash(ctx, filepath.Join(appRoot, "visual", "service.db"))
			if err != nil {
				return err
			}
			expected.EmptySHA256, expected.EmptyBytes = original.SHA256, original.Bytes
			if err = bound.Check(ctx); err != nil {
				return err
			}
			if err = privatefile.JSON(path, expected); err != nil {
				return err
			}
		} else {
			return ErrSourceBusiness
		}
		current, err := fileHash(ctx, filepath.Join(appRoot, "visual", "service.db"))
		if err != nil {
			return err
		}
		backup := filepath.Join(appRoot, "visual-source-empty.db")
		if current.SHA256 != expected.EmptySHA256 && current.SHA256 != expected.TargetSHA256 {
			return ErrSourceBusiness
		}
		if _, err = os.Lstat(backup); os.IsNotExist(err) {
			if current.SHA256 != expected.EmptySHA256 {
				return ErrSourceBusiness
			}
			if err = assemblyCopy(ctx, current, backup, bound.Check); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		before, err := fileHash(ctx, backup)
		if err != nil || before.SHA256 != expected.EmptySHA256 || before.Bytes != expected.EmptyBytes {
			return ErrSourceBusiness
		}
		if current.SHA256 == expected.EmptySHA256 {
			f, err := os.CreateTemp(filepath.Join(appRoot, "visual"), ".source-business-*")
			if err != nil {
				return err
			}
			temporary := f.Name()
			source := FileEvidence{filepath.Join(r.StageRoot, "visual", "service.db"), preserved.TargetBytes, preserved.TargetSHA256}
			if err = assemblyCopyInto(ctx, source, f, bound.Check); err != nil {
				return err
			}
			now, err := fileHash(ctx, current.Path)
			if err != nil || now != current {
				return ErrSourceBusiness
			}
			if err = bound.Check(ctx); err != nil {
				return err
			}
			if err = os.Rename(temporary, current.Path); err != nil {
				return err
			}
			if err = syncDir(filepath.Dir(current.Path)); err != nil {
				return err
			}
		}
		installed, err := fileHash(ctx, current.Path)
		if err != nil || installed.SHA256 != expected.TargetSHA256 || installed.Bytes != expected.TargetBytes {
			return ErrSourceBusiness
		}
		if err = bound.Check(ctx); err != nil {
			return err
		}
		expected.State = "business_staged"
		if err = privatefile.JSON(path, expected); err != nil {
			return err
		}
		result = expected
		return nil
	})
	return result, err
}

// Decode a private checkpoint using the provider's existing strict decoder.
func decode(raw []byte, out any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil {
		return ErrSourceBusiness
	}
	var rest any
	if d.Decode(&rest) != io.EOF {
		return ErrSourceBusiness
	}
	return nil
}
