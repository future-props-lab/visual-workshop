package coregeneration

import (
	"context"
)

// UploadNew starts/continues only this still-live newly admitted upload. Lost
// append acknowledgements are first observed at the exact recorded PendingEnd;
// an unconfirmed chunk is never retried at its old offset.
func (u *Uploads) UploadNew(ctx context.Context, token string, permit *UploadPermit) (UploadRecord, error) {
	if permit == nil || permit.state == nil || permit.state.u != u {
		return UploadRecord{}, uploadConflict()
	}
	p := permit.state
	p.mu.Lock()
	defer p.mu.Unlock()
	in := p.input
	if !u.ready(in) {
		return UploadRecord{}, uploadConflict()
	}
	if err := u.fresh(ctx, token, in); err != nil {
		return UploadRecord{}, err
	}
	file, version, err := u.open(ctx, in)
	if err != nil {
		return UploadRecord{}, err
	}
	defer file.Close()
	if err := verifyUploadFile(ctx, file, version, in); err != nil {
		return UploadRecord{}, err
	}
	record, err := u.Journal.Read(ctx, in.Key())
	if err != nil {
		return record, err
	}
	for {
		if !recordValid(record, in) {
			return UploadRecord{}, uploadConflict()
		}
		if err := u.fresh(ctx, token, in); err != nil {
			return UploadRecord{}, err
		}
		if err := u.check(ctx, in, file, version); err != nil {
			return UploadRecord{}, err
		}
		switch record.Phase {
		case "completed":
			if err := u.fresh(ctx, token, in); err != nil {
				return UploadRecord{}, err
			}
			return record, nil
		case "prepared":
			// Content receipts can be reused across independently authorized
			// attempts. Never reuse the former attempt's phase or live permit.
			resource, callErr := u.Core.FindResource(ctx, token, in.Name, in.MIME, in.SHA256, in.Bytes)
			var observedErr error
			if callErr == nil && resource != nil {
				if !matchesResource(in, *resource) {
					observedErr = uploadConflict()
				} else {
					next := record
					next.Phase = "completed"
					next.Offset = in.Bytes
					next.Resource = resource
					record, observedErr = u.save(ctx, record, next)
				}
			}
			if err := u.fresh(ctx, token, in); err != nil {
				return UploadRecord{}, err
			}
			if callErr != nil {
				return record, callErr
			}
			if observedErr != nil {
				return record, observedErr
			}
			if record.Phase == "completed" {
				continue
			}
			if err := u.check(ctx, in, file, version); err != nil {
				return record, err
			}
			next := record
			next.Phase = "beginning"
			record, err = u.save(ctx, record, next)
			if err != nil {
				return record, err
			}
			// The durable fence is committed before this single Begin request.
			if err = u.fresh(ctx, token, in); err != nil {
				return UploadRecord{}, err
			}
			progress, callErr := u.Core.BeginUpload(ctx, token, in.Name, in.MIME, in.Bytes)
			if callErr == nil {
				if !identity.MatchString(progress.ID) || progress.Offset != 0 || progress.Completed {
					err = uploadConflict()
				} else {
					next = record
					next.UploadID = progress.ID
					next.Phase = "uploading"
					record, err = u.save(ctx, record, next)
				}
			}
			if freshErr := u.fresh(ctx, token, in); freshErr != nil {
				return UploadRecord{}, freshErr
			}
			if callErr != nil {
				return record, uploadUnknown()
			}
			if err != nil {
				return record, err
			}
		case "uploading":
			if record.Offset == in.Bytes {
				if err := verifyUploadFile(ctx, file, version, in); err != nil {
					return record, err
				}
				record, err = u.finish(ctx, token, record)
				if err != nil {
					return record, err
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
				return record, nil
			}
			end := min(record.Offset+UploadChunkBytes, in.Bytes)
			chunk := make([]byte, end-record.Offset)
			if _, err := file.ReadAt(chunk, record.Offset); err != nil {
				return record, err
			}
			if err := u.check(ctx, in, file, version); err != nil {
				return record, err
			}
			next := record
			next.Phase = "appending"
			next.PendingEnd = end
			record, err = u.save(ctx, record, next)
			if err != nil {
				return record, err
			}
			if err = u.fresh(ctx, token, in); err != nil {
				return UploadRecord{}, err
			}
			progress, callErr := u.Core.AppendUpload(ctx, token, record.UploadID, record.Offset, chunk)
			if callErr == nil {
				if progress.ID != record.UploadID || progress.Offset != end || progress.Completed {
					err = uploadConflict()
				} else {
					next = record
					next.Offset = end
					next.PendingEnd = 0
					next.Phase = "uploading"
					record, err = u.save(ctx, record, next)
				}
			}
			if freshErr := u.fresh(ctx, token, in); freshErr != nil {
				return UploadRecord{}, freshErr
			}
			if callErr != nil {
				return record, uploadUnknown()
			}
			if err != nil {
				return record, err
			}
		case "beginning", "appending", "finishing":
			record, err = u.observe(ctx, token, in, true)
			if err != nil {
				return record, err
			}
			if record.Phase == "completed" {
				return record, nil
			}
		default:
			return record, uploadUnknown()
		}
	}
}
