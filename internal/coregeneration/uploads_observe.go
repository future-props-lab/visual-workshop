package coregeneration

import (
	"context"
	"reflect"
)

// Observe never creates an upload or appends bytes. It can finish a positively
// identified existing complete upload and retain its exact immutable receipt.
func (u *Uploads) Observe(ctx context.Context, token string, in UploadInput) (UploadRecord, error) {
	return u.observe(ctx, token, in, false)
}
func (u *Uploads) observe(ctx context.Context, token string, in UploadInput, live bool) (UploadRecord, error) {
	if !u.ready(in) {
		return UploadRecord{}, uploadConflict()
	}
	if err := u.fresh(ctx, token, in); err != nil {
		return UploadRecord{}, err
	}
	record, err := u.Journal.Read(ctx, in.Key())
	if err != nil {
		return record, err
	}
	if !recordValid(record, in) {
		return UploadRecord{}, uploadConflict()
	}
	file, version, err := u.open(ctx, in)
	if err != nil {
		return UploadRecord{}, err
	}
	defer file.Close()
	if err := verifyUploadFile(ctx, file, version, in); err != nil {
		return UploadRecord{}, err
	}
	// Even on a read-only recovery, only a still-current linked original can
	// expose a receipt. Private observed facts remain journaled on late revoke.
	finishRead := func(result UploadRecord, err error) (UploadRecord, error) {
		if err != nil {
			return result, err
		}
		if err := u.check(ctx, in, file, version); err != nil {
			return UploadRecord{}, err
		}
		if err := verifyUploadFile(ctx, file, version, in); err != nil {
			return UploadRecord{}, err
		}
		if err := u.fresh(ctx, token, in); err != nil {
			return UploadRecord{}, err
		}
		return result, nil
	}
	if record.Phase == "completed" {
		return finishRead(record, nil)
	}
	if err := u.fresh(ctx, token, in); err != nil {
		return UploadRecord{}, err
	}
	resource, callErr := u.Core.FindResource(ctx, token, in.Name, in.MIME, in.SHA256, in.Bytes)
	if callErr == nil && resource != nil {
		if !matchesResource(in, *resource) {
			err = uploadConflict()
		} else {
			next := record
			next.Resource = resource
			next.Phase = "completed"
			next.Offset = in.Bytes
			next.PendingEnd = 0
			record, err = u.save(ctx, record, next)
		}
	}
	if freshErr := u.fresh(ctx, token, in); freshErr != nil {
		return UploadRecord{}, freshErr
	}
	if callErr != nil {
		return record, callErr
	}
	if err != nil {
		return record, err
	}
	if record.Phase == "completed" {
		return finishRead(record, nil)
	}
	if record.UploadID == "" {
		return record, uploadUnknown()
	}
	if err := u.fresh(ctx, token, in); err != nil {
		return UploadRecord{}, err
	}
	progress, callErr := u.Core.UploadStatus(ctx, token, record.UploadID)
	if freshErr := u.fresh(ctx, token, in); freshErr != nil {
		return UploadRecord{}, freshErr
	}
	if callErr != nil {
		return record, callErr
	}
	if progress.ID != record.UploadID || progress.Offset < record.Offset || progress.Offset > in.Bytes || (progress.Completed && progress.Offset != in.Bytes) {
		return record, uploadConflict()
	}
	if record.Phase == "appending" && progress.Offset != record.PendingEnd {
		return record, uploadUnknown()
	}
	if record.Phase == "finishing" && progress.Offset != in.Bytes {
		return record, uploadUnknown()
	}
	next := record
	next.Offset = progress.Offset
	next.PendingEnd = 0
	next.Phase = "uploading"
	if !reflect.DeepEqual(next, record) {
		record, err = u.save(ctx, record, next)
		if err != nil {
			return record, err
		}
	}
	if record.Offset != in.Bytes {
		if live {
			return finishRead(record, nil)
		}
		return record, uploadUnknown()
	}
	if err := u.check(ctx, in, file, version); err != nil {
		return record, err
	}
	if err := verifyUploadFile(ctx, file, version, in); err != nil {
		return UploadRecord{}, err
	}
	result, err := u.finish(ctx, token, record)
	return finishRead(result, err)
}
func (u *Uploads) finish(ctx context.Context, token string, record UploadRecord) (UploadRecord, error) {
	in := record.Input
	if record.Phase != "finishing" {
		next := record
		next.Phase = "finishing"
		var err error
		record, err = u.save(ctx, record, next)
		if err != nil {
			return record, err
		}
	}
	if err := u.fresh(ctx, token, in); err != nil {
		return UploadRecord{}, err
	}
	resource, callErr := u.Core.FinishUpload(ctx, token, record.UploadID)
	var err error
	if callErr == nil {
		if !matchesResource(in, resource) {
			err = uploadConflict()
		} else {
			next := record
			next.Resource = &resource
			next.Phase = "completed"
			record, err = u.save(ctx, record, next)
		}
	}
	if freshErr := u.fresh(ctx, token, in); freshErr != nil {
		return UploadRecord{}, freshErr
	}
	if callErr != nil {
		return record, uploadUnknown()
	}
	return record, err
}
