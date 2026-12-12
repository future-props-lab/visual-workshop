package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assetapi"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediarender"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/mediafile"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/google/uuid"
)

var projectUploadID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type projectUploadReader struct {
	context.Context
	io.ReaderAt
}

func (r projectUploadReader) ReadAt(p []byte, n int64) (int, error) {
	if err := r.Err(); err != nil {
		return 0, err
	}
	return r.ReaderAt.ReadAt(p, n)
}
func projectUploadSHA(ctx context.Context, r io.ReaderAt, size int64) (string, error) {
	h := sha256.New()
	n, e := io.CopyBuffer(h, io.NewSectionReader(projectUploadReader{ctx, r}, 0, size), make([]byte, 1<<20))
	if e != nil {
		return "", e
	}
	if n != size {
		return "", io.ErrUnexpectedEOF
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func (s *ProjectFiles) verifyUpload(ctx context.Context, in projectUploadScope, r projectUploadReceipt, fresh func(context.Context) error) (assets.File, error) {
	if r.State != "published" || r.Original == nil {
		return assets.File{}, projectUploadPending()
	}
	expected := r.Original.asset()
	if err := validateProjectUploadAsset(in, expected); err != nil {
		return assets.File{}, err
	}
	check := func(ctx context.Context) error { return s.check(ctx, in.Owner, in.Project, fresh) }
	if err := s.verifyOriginal(ctx, expected, in.SHA256, check, projectUploadConflict); err != nil {
		return assets.File{}, err
	}
	return expected.File(), nil
}

// A receipt never authorizes reading another user's file or a replaced original.
func (s *ProjectFiles) verifyOriginal(ctx context.Context, expected assets.Asset, digest string, fresh func(context.Context) error, conflict func() error) error {
	f, current, e := s.Originals.Content(ctx, expected.OwnerID, expected.ID)
	if e != nil {
		return e
	}
	defer f.Close()
	if current != expected {
		return conflict()
	}
	before, e := f.Stat()
	if e != nil {
		return e
	}
	sha, e := projectUploadSHA(ctx, f, expected.ByteSize)
	if e != nil {
		return e
	}
	if sha != digest {
		return conflict()
	}
	if e = fresh(ctx); e != nil {
		return e
	}
	again, latest, e := s.Originals.Content(ctx, expected.OwnerID, expected.ID)
	if e != nil {
		return e
	}
	defer again.Close()
	after, e := again.Stat()
	if e != nil {
		return e
	}
	if latest != current || !mediarender.SameOriginalVersion(before, after) {
		return conflict()
	}
	return fresh(ctx)
}

// UploadProject reserves a private intent before staging. Only this invocation's
// known-new intent may prepare a physical original; old/unknown rows only read.
func (s *ProjectFiles) UploadProject(ctx context.Context, owner, project string, input assetapi.ProjectUpload, fresh func(context.Context) error) (out assets.File, problem error) {
	if err := s.check(ctx, owner, project, fresh); err != nil {
		return out, err
	}
	if !projectUploadID.MatchString(owner) || !projectUploadID.MatchString(project) || !projectUploadID.MatchString(input.RequestID) || input.Source == nil {
		return out, fault.New(422, "validation_error", "上传范围或操作编号无效")
	}
	maximum := input.MaxBytes
	if maximum <= 0 || maximum > 200<<20 {
		maximum = 200 << 20
	}
	if input.ByteSize <= 0 || input.ByteSize > maximum {
		return out, fault.New(413, "file_too_large", "文件为空或超过大小限制")
	}
	source := input.Source
	// Source normalizes SVG uploads; this bounded special case never buffers video.
	if strings.EqualFold(filepath.Ext(input.Filename), ".svg") {
		if input.ByteSize > 2<<20 {
			return out, fault.New(413, "file_too_large", "SVG 超过大小限制")
		}
		raw, e := io.ReadAll(io.NewSectionReader(projectUploadReader{ctx, source}, 0, input.ByteSize))
		if e != nil {
			return out, e
		}
		_, normalized, e := mediafile.Validate(input.Filename, input.MIME, raw, maximum)
		if e != nil {
			return out, e
		}
		source = bytes.NewReader(normalized)
		input.ByteSize = int64(len(normalized))
	}
	info, err := mediafile.ValidateOriginalReader(ctx, input.Filename, input.MIME, source, input.ByteSize, maximum)
	if err != nil {
		return out, err
	}
	name := strings.TrimSpace(input.DisplayName)
	if name == "" {
		name = info.Filename
	}
	name = projectFileName(name, info.Filename)
	if name == "" || !utf8.ValidString(name) {
		return out, fault.New(422, "validation_error", "文件名称无效")
	}
	digest, err := projectUploadSHA(ctx, source, input.ByteSize)
	if err != nil {
		return out, err
	}
	scope := projectUploadScope{Owner: owner, Project: project, RequestID: input.RequestID, Filename: info.Filename, MIME: info.MIME, Kind: info.Kind, Name: name, SHA256: digest, Bytes: input.ByteSize}
	if input.FolderID != nil {
		v := *input.FolderID
		scope.Folder = &v
	}
	if err = s.check(ctx, owner, project, fresh); err != nil {
		return out, err
	}
	if _, err = privatefile.CheckRoot(s.StagingRoot); err != nil {
		return out, err
	}
	receipt, created, err := s.claimUpload(ctx, scope)
	if err != nil {
		return out, err
	}
	if !created {
		return s.verifyUpload(ctx, scope, receipt, fresh)
	}
	directory, err := privatefile.OpenDirectory(s.StagingRoot, "visual-project-uploads", true)
	if err != nil {
		return out, err
	}
	defer directory.Close()
	childID := uuid.NewString()
	child, err := directory.Child(childID, true)
	if err != nil {
		return out, err
	}
	defer child.Close()
	defer func() {
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		problem = errors.Join(problem, directory.RemoveDirectory(clean, childID))
	}()
	n, err := child.Replace(ctx, "original", io.NewSectionReader(projectUploadReader{ctx, source}, 0, scope.Bytes), scope.Bytes, func(prior *os.File) error {
		if prior != nil {
			return projectUploadConflict()
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if n != scope.Bytes {
		return out, io.ErrUnexpectedEOF
	}
	file, err := child.Open("original", scope.Bytes)
	if err != nil {
		return out, err
	}
	defer file.Close()
	copied, err := projectUploadSHA(ctx, file, scope.Bytes)
	if err != nil {
		return out, err
	}
	if copied != scope.SHA256 {
		return out, projectUploadConflict()
	}
	if err = s.check(ctx, owner, project, fresh); err != nil {
		return out, err
	}
	placement := assets.Asset{ProjectID: sql.NullString{String: project, Valid: true}}
	if scope.Folder != nil {
		placement.FolderID = sql.NullString{String: *scope.Folder, Valid: true}
	}
	lease, err := s.Originals.PrepareOriginal(ctx, assets.OriginalRequest{Owner: owner, RequestID: scope.receiptID(), Filename: scope.Filename, MIME: scope.MIME, SHA256: scope.SHA256, ByteSize: scope.Bytes, MaxBytes: maximum, Placement: placement}, file)
	if lease != nil {
		defer func() { problem = errors.Join(problem, lease.Close()) }()
	}
	if err != nil {
		return out, err
	}
	if lease == nil {
		return out, projectUploadPending()
	}
	discard := func(cause error) error {
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return errors.Join(cause, lease.DiscardKnownRollback(clean))
	}
	a := lease.Record()
	a.DisplayName = scope.Name
	if err = validateProjectUploadAsset(scope, a); err != nil {
		return out, discard(err)
	}
	if err = s.check(ctx, owner, project, fresh); err != nil {
		return out, discard(err)
	}
	if err = s.stageUpload(ctx, scope, a); err != nil {
		return out, err
	} // a lost acknowledgement retains the only original
	if err = s.check(ctx, owner, project, fresh); err != nil {
		return out, err
	} // staged evidence is retained for explicit review
	if err = s.publishUpload(ctx, scope, a); err != nil {
		var rollback projectPublishRollback
		if errors.As(err, &rollback) {
			return out, discard(err)
		}
		return out, err
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err = lease.Committed(finish); err != nil {
		return out, err
	}
	if err = s.check(ctx, owner, project, fresh); err != nil {
		return out, err
	}
	return a.File(), nil
}
