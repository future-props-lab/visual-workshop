package storage

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assetapi"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

// ProjectUploadReceipt is observation only. The caller's current authority can
// read an owned old receipt, but never reacquire its original writer permit.
func (s *ProjectFiles) ProjectUploadReceipt(ctx context.Context, owner, project, request string, fresh func(context.Context) error) (assetapi.ProjectUploadStatus, error) {
	out := assetapi.ProjectUploadStatus{RequestID: request, State: "pending"}
	if err := s.check(ctx, owner, project, fresh); err != nil {
		return out, err
	}
	if !projectUploadID.MatchString(request) {
		return out, fault.New(422, "validation_error", "上传操作编号无效")
	}
	id := (projectUploadScope{Owner: owner, RequestID: request}).receiptID()
	var raw string
	err := s.DB.QueryRowContext(ctx, `SELECT result FROM asset_upload_receipts WHERE owner_user_id=? AND id=?`, owner, id).Scan(&raw)
	if err == sql.ErrNoRows {
		return out, fault.New(404, "not_found", "上传回执尚不存在；不能据此重新上传")
	}
	if err != nil {
		return out, err
	}
	var hint projectUploadReceipt
	if json.Unmarshal([]byte(raw), &hint) != nil || hint.Scope.Project != project || hint.Scope.Owner != owner || hint.Scope.RequestID != request {
		return out, fault.New(404, "not_found", "上传回执不存在")
	}
	record, err := projectUploadRead(ctx, s.DB, hint.Scope)
	if err != nil {
		return out, err
	}
	if record == nil {
		return out, projectUploadPending()
	}
	if record.State == "published" {
		file, err := s.verifyUpload(ctx, record.Scope, *record, fresh)
		if err != nil {
			return out, err
		}
		out.State = "completed"
		out.File = &file
	}
	return out, s.check(ctx, owner, project, fresh)
}
