package coregeneration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
)

// Prepare validates the scoped original before journal admission. Only a newly
// committed prepared record receives a process-local permit. Repeated/unknown
// admissions can be observed, never converted into a new permit.
func (u *Uploads) Prepare(ctx context.Context, token string, in UploadInput) (UploadRecord, *UploadPermit, error) {
	if !u.ready(in) {
		return UploadRecord{}, nil, uploadConflict()
	}
	if err := u.fresh(ctx, token, in); err != nil {
		return UploadRecord{}, nil, err
	}
	file, version, err := u.open(ctx, in)
	if err != nil {
		return UploadRecord{}, nil, err
	}
	defer file.Close()
	if err := verifyUploadFile(ctx, file, version, in); err != nil {
		return UploadRecord{}, nil, err
	}
	if err := u.fresh(ctx, token, in); err != nil {
		return UploadRecord{}, nil, err
	}
	record, created, err := u.Journal.Admit(ctx, in)
	if err != nil {
		return record, nil, err
	}
	if !recordValid(record, in) {
		return record, nil, uploadConflict()
	}
	if !created {
		return record, nil, nil
	}
	if record.Phase != "prepared" || record.Sequence != 0 {
		return record, nil, uploadConflict()
	}
	return record, &UploadPermit{state: &uploadPermitState{u: u, input: in}}, nil
}
func (u *Uploads) open(ctx context.Context, in UploadInput) (*os.File, os.FileInfo, error) {
	file, fact, err := u.Originals.Open(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	if file == nil {
		return nil, nil, uploadConflict()
	}
	if !matchesOriginal(in, fact) {
		file.Close()
		return nil, nil, uploadConflict()
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != in.Bytes {
		file.Close()
		return nil, nil, uploadConflict()
	}
	return file, info, nil
}
func (u *Uploads) check(ctx context.Context, in UploadInput, file *os.File, version os.FileInfo) error {
	fact, err := u.Originals.Check(ctx, in)
	if err != nil {
		return err
	}
	now, err := file.Stat()
	if err != nil {
		return err
	}
	if !matchesOriginal(in, fact) || !sameUploadVersion(version, now) {
		return uploadConflict()
	}
	return nil
}
func verifyUploadFile(ctx context.Context, file *os.File, before os.FileInfo, in UploadInput) error {
	digest, err := fingerprintOriginal(ctx, file, before, in.Bytes)
	if err != nil {
		return err
	}
	if digest != in.SHA256 {
		return uploadConflict()
	}
	return nil
}

// FingerprintOriginal hashes an already authorized, held regular FD without
// changing its offset. It grants no asset scope and retains no path or handle.
// The caller must separately recheck current metadata and original authority.
func FingerprintOriginal(ctx context.Context, file *os.File, size int64) (string, error) {
	if file == nil || size < 1 || size > MaxOriginalBytes {
		return "", uploadConflict()
	}
	before, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !before.Mode().IsRegular() || before.Size() != size {
		return "", uploadConflict()
	}
	return fingerprintOriginal(ctx, file, before, size)
}

func fingerprintOriginal(ctx context.Context, file *os.File, before os.FileInfo, size int64) (string, error) {
	hash := sha256.New()
	buffer := make([]byte, UploadChunkBytes)
	var offset int64
	for offset < size {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := file.ReadAt(buffer[:min(int64(len(buffer)), size-offset)], offset)
		if err != nil && err != io.EOF {
			return "", err
		}
		if n == 0 {
			return "", uploadConflict()
		}
		hash.Write(buffer[:n])
		offset += int64(n)
	}
	now, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !sameUploadVersion(before, now) {
		return "", uploadConflict()
	}
	return hex.EncodeToString(hash.Sum(nil)), ctx.Err()
}
