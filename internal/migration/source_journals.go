package migration

import (
	"context"
	"io"
	"os"
	"path/filepath"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
)

// settleEmptyTargetJournal retains side files left by a read-only SQLite probe.
// It runs only under the original paused installation lease. The main DB must
// still match its independently verified complete bytes, and both WAL/rollback
// journals must be empty; any real uncheckpointed state remains blocked.
func settleEmptyTargetJournal(ctx context.Context, expected FileEvidence, root string, check func(context.Context) error) error {
	if check == nil {
		return ErrSourceBusiness
	}
	if err := check(ctx); err != nil {
		return err
	}
	files := map[string]os.FileInfo{}
	for _, suffix := range []string{"-wal", "-journal", "-shm"} {
		st, err := os.Lstat(expected.Path + suffix)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 {
			return ErrSourceBusiness
		}
		if suffix != "-shm" && st.Size() != 0 {
			return ErrSourceBusiness
		}
		if suffix == "-shm" && st.Size() != 32768 && st.Size() != 0 {
			return ErrSourceBusiness
		}
		files[suffix] = st
	}
	if len(files) == 0 {
		return nil
	}
	held, err := openSource(expected, false)
	if err != nil {
		return err
	}
	defer held.f.Close()
	if err = held.copy(ctx, io.Discard, expected); err != nil {
		return err
	}
	if err = check(ctx); err != nil {
		return err
	}
	backup, err := os.MkdirTemp(root, ".source-read-journals-")
	if err != nil {
		return err
	}
	if err = privatefile.JSON(filepath.Join(backup, "intent.json"), map[string]any{"version": 1, "main_database_sha256": expected.SHA256, "state": "retaining_empty_read_journals"}); err != nil {
		return err
	}
	for _, suffix := range []string{"-wal", "-journal", "-shm"} {
		before, ok := files[suffix]
		if !ok {
			continue
		}
		now, err := os.Lstat(expected.Path + suffix)
		if err != nil || !os.SameFile(before, now) || before.Size() != now.Size() || before.Mode() != now.Mode() || !before.ModTime().Equal(now.ModTime()) || held.check() != nil {
			return ErrSourceBusiness
		}
		if err = check(ctx); err != nil {
			return err
		}
		if err = os.Rename(expected.Path+suffix, filepath.Join(backup, "retained"+suffix)); err != nil {
			return err
		}
	}
	if err = syncDir(backup); err != nil {
		return err
	}
	if err = syncDir(filepath.Dir(expected.Path)); err != nil {
		return err
	}
	return check(ctx)
}
