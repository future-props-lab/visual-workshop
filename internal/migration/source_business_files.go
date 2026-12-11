package migration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"syscall"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
)

type sourceHeld struct {
	f        *os.File
	info     os.FileInfo
	path     string
	database bool
}

func noLinks(path string) error {
	for p := path; ; p = filepath.Dir(p) {
		s, e := os.Lstat(p)
		if e != nil || s.Mode()&os.ModeSymlink != 0 {
			return ErrSourceBusiness
		}
		if p == filepath.Dir(p) {
			return nil
		}
	}
}
func noJournal(path string) error {
	for _, suffix := range []string{"-wal", "-journal", "-shm"} {
		s, e := os.Lstat(path + suffix)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil || !s.Mode().IsRegular() || s.Size() != 0 {
			return ErrSourceBusiness
		}
	}
	return nil
}
func openSource(ev FileEvidence, database bool) (*sourceHeld, error) {
	if !filepath.IsAbs(ev.Path) || !digest(ev.SHA256) || ev.Bytes <= 0 || noLinks(ev.Path) != nil {
		return nil, ErrSourceBusiness
	}
	f, e := os.OpenFile(ev.Path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, ErrSourceBusiness
	}
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() != ev.Bytes {
		f.Close()
		return nil, ErrSourceBusiness
	}
	h := &sourceHeld{f, st, ev.Path, database}
	if h.check() != nil {
		f.Close()
		return nil, ErrSourceBusiness
	}
	return h, nil
}
func changeTime(st os.FileInfo) any {
	v := reflect.ValueOf(st.Sys())
	if v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	for _, name := range []string{"Ctimespec", "Ctim"} {
		f := v.FieldByName(name)
		if f.IsValid() {
			return f.Interface()
		}
	}
	return nil
}
func (h *sourceHeld) check() error {
	n, e := h.f.Stat()
	p, pe := os.Lstat(h.path)
	if e != nil || pe != nil || !p.Mode().IsRegular() || !os.SameFile(h.info, p) || !os.SameFile(h.info, n) || n.Size() != h.info.Size() || n.Mode() != h.info.Mode() || !n.ModTime().Equal(h.info.ModTime()) || changeTime(h.info) == nil || !reflect.DeepEqual(changeTime(h.info), changeTime(n)) || noLinks(h.path) != nil {
		return ErrSourceBusiness
	}
	if h.database {
		return noJournal(h.path)
	}
	return nil
}

type sourceReader struct {
	ctx context.Context
	r   io.Reader
}

func (r sourceReader) Read(p []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.r.Read(p)
}
func (h *sourceHeld) copy(ctx context.Context, w io.Writer, ev FileEvidence) error {
	if h.check() != nil {
		return ErrSourceBusiness
	}
	if _, e := h.f.Seek(0, 0); e != nil {
		return ErrSourceBusiness
	}
	sum := sha256.New()
	n, e := io.CopyBuffer(io.MultiWriter(w, sum), io.LimitReader(sourceReader{ctx, h.f}, ev.Bytes+1), make([]byte, 128<<10))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if e != nil || n != ev.Bytes || hex.EncodeToString(sum.Sum(nil)) != ev.SHA256 {
		return ErrSourceBusiness
	}
	return h.check()
}
func copyExclusive(ctx context.Context, h *sourceHeld, ev FileEvidence, path string) error {
	if noLinks(filepath.Dir(path)) != nil {
		return ErrSourceBusiness
	}
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return ErrSourceBusiness
	}
	defer f.Close()
	if e = h.copy(ctx, f, ev); e != nil {
		return e
	}
	if f.Sync() != nil {
		return ErrSourceBusiness
	}
	return syncDir(filepath.Dir(path))
}
func fileHash(ctx context.Context, path string) (FileEvidence, error) {
	if noLinks(path) != nil || noJournal(path) != nil {
		return FileEvidence{}, ErrSourceBusiness
	}
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return FileEvidence{}, ErrSourceBusiness
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > sourceBusinessLimit {
		return FileEvidence{}, ErrSourceBusiness
	}
	h := &sourceHeld{f, st, path, true}
	sum := sha256.New()
	n, e := io.CopyBuffer(sum, io.LimitReader(sourceReader{ctx, f}, st.Size()+1), make([]byte, 128<<10))
	if ctx.Err() != nil {
		return FileEvidence{}, ctx.Err()
	}
	if e != nil || n != st.Size() || h.check() != nil {
		return FileEvidence{}, ErrSourceBusiness
	}
	if f.Sync() != nil {
		return FileEvidence{}, ErrSourceBusiness
	}
	return FileEvidence{path, n, hex.EncodeToString(sum.Sum(nil))}, nil
}
func syncDir(path string) error {
	d, e := os.Open(path)
	if e != nil {
		return ErrSourceBusiness
	}
	defer d.Close()
	if d.Sync() != nil {
		return ErrSourceBusiness
	}
	return nil
}
func writeExclusive(root, name string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return ErrSourceBusiness
	}
	f, e := os.OpenFile(filepath.Join(root, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return ErrSourceBusiness
	}
	defer f.Close()
	if _, e = f.Write(b); e != nil {
		return ErrSourceBusiness
	}
	if f.Sync() != nil {
		return ErrSourceBusiness
	}
	return syncDir(root)
}
func readRecord(root, name string, v any) error {
	d, e := privatefile.OpenDirectory(filepath.Dir(root), filepath.Base(root), false)
	if e != nil {
		return ErrSourceBusiness
	}
	defer d.Close()
	f, e := d.Open(name, 1<<20)
	if e != nil {
		return ErrSourceBusiness
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if e != nil || len(b) > 1<<20 {
		return ErrSourceBusiness
	}
	return decodeStrict(b, v)
}

type heldRoot struct {
	*os.File
	path string
	info os.FileInfo
}

func holdRoot(path string) (*heldRoot, error) {
	if _, e := privatefile.CheckRoot(path); e != nil {
		return nil, ErrSourceBusiness
	}
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return nil, ErrSourceBusiness
	}
	st, e := f.Stat()
	if e != nil {
		f.Close()
		return nil, ErrSourceBusiness
	}
	return &heldRoot{f, path, st}, nil
}
func (h *heldRoot) check() error {
	s, e := os.Lstat(h.path)
	if e != nil || !s.IsDir() || !os.SameFile(h.info, s) || s.Mode().Perm() != 0700 || noLinks(h.path) != nil {
		return ErrSourceBusiness
	}
	return nil
}
func exactNames(root string, want []string) error {
	if noLinks(root) != nil {
		return ErrSourceBusiness
	}
	entries, e := os.ReadDir(root)
	if e != nil {
		return ErrSourceBusiness
	}
	got := []string{}
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 {
			return ErrSourceBusiness
		}
		got = append(got, entry.Name())
	}
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		return ErrSourceBusiness
	}
	return nil
}

// Token walking rejects duplicate keys before any map can overwrite them. The
// bounded manifest is metadata only; no business JSON is decoded by this reader.
func uniqueJSON(d *json.Decoder, depth int) error {
	if depth > 64 {
		return ErrSourceBusiness
	}
	t, e := d.Token()
	if e != nil {
		return ErrSourceBusiness
	}
	switch t {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			k, e := d.Token()
			s, ok := k.(string)
			if e != nil || !ok || seen[s] {
				return ErrSourceBusiness
			}
			seen[s] = true
			if uniqueJSON(d, depth+1) != nil {
				return ErrSourceBusiness
			}
		}
		t, e = d.Token()
		if e != nil || t != json.Delim('}') {
			return ErrSourceBusiness
		}
	case json.Delim('['):
		for d.More() {
			if uniqueJSON(d, depth+1) != nil {
				return ErrSourceBusiness
			}
		}
		t, e = d.Token()
		if e != nil || t != json.Delim(']') {
			return ErrSourceBusiness
		}
	}
	return nil
}
func decodeStrict(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if uniqueJSON(d, 0) != nil {
		return ErrSourceBusiness
	}
	if _, e := d.Token(); e != io.EOF {
		return ErrSourceBusiness
	}
	d = json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil {
		return ErrSourceBusiness
	}
	return nil
}
func verifyManifest(ctx context.Context, r SourceBusinessRequest) error {
	h, e := openSource(r.Manifest, false)
	if e != nil {
		return e
	}
	defer h.f.Close()
	var b bytes.Buffer
	if e = h.copy(ctx, &b, r.Manifest); e != nil {
		return e
	}
	var m struct {
		Files map[string]struct {
			Bytes  int64  `json:"bytes"`
			SHA256 string `json:"sha256"`
			Mode   uint32 `json:"mode"`
		} `json:"files"`
		Symlinks map[string]string `json:"symlinks"`
	}
	if decodeStrict(b.Bytes(), &m) != nil {
		return ErrSourceBusiness
	}
	ev, ok := m.Files[SourceBusinessPath]
	if !ok || ev.Bytes != r.Database.Bytes || ev.SHA256 != r.Database.SHA256 || ev.Mode&0170000 != 0 || ev.Mode&0077 != 0 {
		return ErrSourceBusiness
	}
	for p := SourceBusinessPath; p != "."; p = filepath.ToSlash(filepath.Dir(p)) {
		if _, ok := m.Symlinks[p]; ok {
			return ErrSourceBusiness
		}
	}
	return nil
}
