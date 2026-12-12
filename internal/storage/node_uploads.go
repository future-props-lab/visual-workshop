package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assetapi"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/mediafile"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

type MaterialUpload = project.MaterialUpload
type NodeUploads struct {
	Files    *ProjectFiles
	Projects *Projects
}
type nodeUploadReceipt struct {
	Schema           int             `json:"schema_version"`
	Kind             string          `json:"kind"`
	State            string          `json:"state"`
	Request          string          `json:"request_id"`
	Canvas           *project.Canvas `json:"canvas,omitempty"`
	ReferenceRequest string          `json:"reference_request,omitempty"`
}
type MaterialUploadStatus = project.MaterialUploadStatus

func nodeUploadKey(request string) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("fpl-native-material-upload-v1\x00"+request)).String()
}
func nodeUploadPending() error {
	return fault.New(503, "visual_upload_unconfirmed", "上传或画布发布尚未确认；请核对原操作，不要重复上传")
}
func nodeUploadConflict() error {
	return fault.New(409, "idempotency_conflict", "同一上传操作编号不能用于不同内容或位置")
}

func nodeUploadHash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func validNodeUploadHash(value string) bool {
	raw, e := hex.DecodeString(value)
	return e == nil && len(raw) == 32 && hex.EncodeToString(raw) == value
}

func loadNodeUpload(ctx context.Context, q query, owner, projectID, request string) (nodeUploadReceipt, string, error) {
	var raw, fp string
	e := q.QueryRowContext(ctx, `SELECT result,fingerprint FROM project_operation_receipts WHERE owner_user_id=? AND resource_kind='visual' AND resource_id=? AND request_id=?`, owner, projectID, nodeUploadKey(request)).Scan(&raw, &fp)
	if e != nil {
		return nodeUploadReceipt{}, "", e
	}
	decoded, decodeErr := operations.ResolveResult(ctx, q, operations.Scope{Owner: owner, Kind: "visual", Resource: projectID, Request: nodeUploadKey(request), Fingerprint: fp}, []byte(raw))
	if decodeErr != nil {
		return nodeUploadReceipt{}, "", decodeErr
	}
	raw = string(decoded)
	var r nodeUploadReceipt
	if len(raw) > 16<<20 || json.Unmarshal([]byte(raw), &r) != nil || r.Schema != 1 || r.Kind != "material-upload" || r.Request != request || !validNodeUploadHash(fp) || (r.State != "pending" && r.State != "completed") || (r.State == "pending" && (r.Canvas != nil || r.ReferenceRequest != "")) || (r.State == "completed" && (r.Canvas == nil || r.Canvas.ProjectID != projectID || r.ReferenceRequest == "")) {
		return r, "", nodeUploadConflict()
	}
	canonical, _ := json.Marshal(r)
	if !bytes.Equal(canonical, []byte(raw)) {
		return r, "", nodeUploadConflict()
	}
	return r, fp, nil
}
func (s *NodeUploads) Status(ctx context.Context, owner, projectID, request string, fresh func(context.Context) error) (MaterialUploadStatus, error) {
	if s == nil || s.Files == nil || s.Projects == nil || s.Projects.References == nil {
		return MaterialUploadStatus{}, fault.New(503, "visual_upload_unavailable", "画布上传提供方尚未连接")
	}
	if !projectUploadID.MatchString(request) {
		return MaterialUploadStatus{}, fault.New(422, "validation_error", "上传操作编号无效")
	}
	if e := s.Files.check(ctx, owner, projectID, fresh); e != nil {
		return MaterialUploadStatus{}, e
	}
	r, _, e := loadNodeUpload(ctx, s.Projects.db, owner, projectID, request)
	if errors.Is(e, sql.ErrNoRows) {
		return MaterialUploadStatus{}, fault.New(404, "not_found", "上传操作尚无回执")
	}
	if e != nil {
		return MaterialUploadStatus{}, e
	}
	if r.State == "completed" {
		if e = s.Projects.References.Deliver(ctx, owner, r.ReferenceRequest); e != nil {
			return MaterialUploadStatus{}, nodeUploadPending()
		}
	}
	if e = fresh(ctx); e != nil {
		return MaterialUploadStatus{}, e
	}
	return MaterialUploadStatus{RequestID: request, State: r.State, Canvas: r.Canvas}, nil
}

// Material stages the original through the project's existing upload journal,
// then publishes the node, output history, retention outcome and operation receipt
// in the same business transaction. Old/unknown admissions never stage again.
func (s *NodeUploads) Material(ctx context.Context, owner, projectID string, in MaterialUpload, fresh func(context.Context) error) (project.Canvas, error) {
	if s == nil || s.Files == nil || s.Projects == nil || s.Projects.References == nil {
		return project.Canvas{}, fault.New(503, "visual_upload_unavailable", "画布上传提供方尚未连接")
	}
	if !projectUploadID.MatchString(in.RequestID) || in.Expected < 0 || in.Source == nil || math.IsNaN(in.X) || math.IsNaN(in.Y) || math.IsInf(in.X, 0) || math.IsInf(in.Y, 0) || math.Abs(in.X) > 1e6 || math.Abs(in.Y) > 1e6 || utf8.RuneCountInString(in.CategoryID) > 64 || utf8.RuneCountInString(in.Group) > 120 {
		return project.Canvas{}, fault.New(422, "validation_error", "上传范围、位置或操作编号无效")
	}
	if in.ByteSize <= 0 || in.ByteSize > 200<<20 {
		return project.Canvas{}, fault.New(413, "file_too_large", "文件为空或超过大小限制")
	}
	if e := s.Files.check(ctx, owner, projectID, fresh); e != nil {
		return project.Canvas{}, e
	}
	if e := operations.PrepareSession(ctx, s.Projects.db); e != nil {
		return project.Canvas{}, e
	}
	// Match ordinary Source upload normalization, while custody import keeps old
	// bytes unchanged. Only the explicitly bounded SVG body is held in memory.
	inputSHA, e := projectUploadSHA(ctx, in.Source, in.ByteSize)
	if e != nil {
		return project.Canvas{}, e
	}
	inputSize := in.ByteSize
	if strings.EqualFold(filepath.Ext(in.Filename), ".svg") {
		if in.ByteSize <= 0 || in.ByteSize > 2<<20 {
			return project.Canvas{}, fault.New(413, "file_too_large", "SVG 超过大小限制")
		}
		raw, e := io.ReadAll(io.NewSectionReader(projectUploadReader{ctx, in.Source}, 0, in.ByteSize))
		if e != nil {
			return project.Canvas{}, e
		}
		_, normalized, e := mediafile.Validate(in.Filename, in.MIME, raw, 2<<20)
		if e != nil {
			return project.Canvas{}, e
		}
		in.Source = bytes.NewReader(normalized)
		in.ByteSize = int64(len(normalized))
	}
	info, e := mediafile.ValidateOriginalReader(ctx, in.Filename, in.MIME, in.Source, in.ByteSize, 200<<20)
	if e != nil {
		return project.Canvas{}, e
	}
	if !slices.Contains([]string{"image", "video", "audio"}, info.Kind) {
		return project.Canvas{}, fault.New(422, "invalid_file_content", "画布只接受图片、视频或音频素材")
	}
	sha := inputSHA
	if strings.EqualFold(filepath.Ext(in.Filename), ".svg") {
		sha, e = projectUploadSHA(ctx, in.Source, in.ByteSize)
		if e != nil {
			return project.Canvas{}, e
		}
	}
	binding, _ := json.Marshal(struct {
		Operation, Request, Filename, MIME, SHA, Category, Group string
		Bytes, Expected                                          int64
		X, Y                                                     float64
		InputSHA                                                 string
		InputBytes                                               int64
	}{"material-upload-v1", in.RequestID, info.Filename, info.MIME, sha, in.CategoryID, in.Group, in.ByteSize, in.Expected, in.X, in.Y, inputSHA, inputSize})
	fingerprint := nodeUploadHash(binding)
	old, fp, e := loadNodeUpload(ctx, s.Projects.db, owner, projectID, in.RequestID)
	if e == nil && fp != fingerprint {
		return project.Canvas{}, nodeUploadConflict()
	}
	if e == nil && old.State == "completed" {
		status, e := s.Status(ctx, owner, projectID, in.RequestID, fresh)
		if e != nil {
			return project.Canvas{}, e
		}
		return *status.Canvas, nil
	}
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return project.Canvas{}, e
	}
	current, e := s.Projects.Canvas(ctx, owner, projectID)
	if e != nil {
		return project.Canvas{}, e
	}
	if current.Revision != in.Expected {
		return project.Canvas{}, fault.Revision(in.Expected, current.Revision, current)
	}
	var categories []project.Category
	if json.Unmarshal(current.Categories, &categories) != nil {
		return project.Canvas{}, nodeUploadConflict()
	}
	var category *project.Category
	for i := range categories {
		if categories[i].ID == in.CategoryID {
			category = &categories[i]
			break
		}
	}
	if in.CategoryID != "" && category == nil {
		return project.Canvas{}, fault.New(422, "invalid_canvas", "上传目标分类不存在")
	}
	if category != nil && project.DesignCategoryKind(category.ID, strings.TrimSpace(category.Name)) != "" {
		return project.Canvas{}, fault.New(422, "design_card_required", "请从设定库引入角色、场景或道具")
	}
	if in.Group != "" && (category == nil || !slices.Contains(category.Groups, in.Group)) {
		return project.Canvas{}, fault.New(422, "invalid_canvas", "上传目标分组不存在")
	}
	created := false
	e = sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		r, fp, err := loadNodeUpload(ctx, tx, owner, projectID, in.RequestID)
		if err == nil {
			if fp != fingerprint {
				return nodeUploadConflict()
			}
			if r.State == "completed" {
				return nodeUploadPending()
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		pending, _ := json.Marshal(nodeUploadReceipt{Schema: 1, Kind: "material-upload", State: "pending", Request: in.RequestID})
		if err = canvasWriteOne(ctx, tx, `INSERT INTO project_operation_receipts(owner_user_id,resource_kind,resource_id,request_id,fingerprint,result,created_at) VALUES(?,'visual',?,?,?,?,?)`, owner, projectID, nodeUploadKey(in.RequestID), fingerprint, string(pending), stamp()); err != nil {
			return err
		}
		actual, fp, err := loadNodeUpload(ctx, tx, owner, projectID, in.RequestID)
		if err != nil {
			return err
		}
		if fp != fingerprint || actual.State != "pending" {
			return nodeUploadConflict()
		}
		created = true
		return nil
	})
	if e != nil {
		return project.Canvas{}, e
	}
	var file assets.File
	if created {
		file, e = s.Files.UploadProject(ctx, owner, projectID, assetapi.ProjectUpload{RequestID: nodeUploadKey(in.RequestID), Filename: info.Filename, MIME: info.MIME, Source: in.Source, ByteSize: in.ByteSize, MaxBytes: 200 << 20}, fresh)
	} else {
		var status assetapi.ProjectUploadStatus
		status, e = s.Files.ProjectUploadReceipt(ctx, owner, projectID, nodeUploadKey(in.RequestID), fresh)
		if e == nil && status.State == "completed" && status.File != nil {
			file = *status.File
		} else {
			return project.Canvas{}, nodeUploadPending()
		}
	}
	if e != nil {
		return project.Canvas{}, e
	}
	var nodes []json.RawMessage
	if json.Unmarshal(current.Nodes, &nodes) != nil {
		return project.Canvas{}, nodeUploadConflict()
	}
	title := []rune(file.DisplayName)
	if len(title) > 120 {
		title = title[:120]
	}
	node, _ := json.Marshal(map[string]any{"id": nodeUploadKey(owner + "\x00" + projectID + "\x00" + in.RequestID), "kind": file.Kind, "title": string(title), "position": map[string]float64{"x": in.X, "y": in.Y}, "asset_id": file.ID, "category_id": nilIfEmpty(in.CategoryID), "group": nilIfEmpty(in.Group)})
	nodes = append(nodes, node)
	body, _ := json.Marshal(map[string]any{"expected_revision": jsonio.Integer64(current.Revision), "nodes": nodes, "edges": current.Edges})
	canvas, e := project.DecodeCanvas(body)
	if e != nil {
		return project.Canvas{}, e
	}
	return s.Projects.putCanvas(ctx, owner, projectID, canvas, fresh, func(ctx context.Context, tx *sql.Tx, saved project.Canvas, reference string) error {
		old, fp, e := loadNodeUpload(ctx, tx, owner, projectID, in.RequestID)
		if e != nil {
			return e
		}
		if fp != fingerprint || old.State != "pending" {
			return nodeUploadConflict()
		}
		result, _ := json.Marshal(nodeUploadReceipt{1, "material-upload", "completed", in.RequestID, &saved, reference})
		stored, encodeErr := operations.StoreSessionResult(ctx, tx, operations.Scope{Owner: owner, Kind: "visual", Resource: projectID, Request: nodeUploadKey(in.RequestID), Fingerprint: fingerprint}, result)
		if encodeErr != nil {
			return encodeErr
		}
		if e = canvasWriteOne(ctx, tx, `UPDATE project_operation_receipts SET result=? WHERE owner_user_id=? AND resource_kind='visual' AND resource_id=? AND request_id=? AND fingerprint=?`, string(stored), owner, projectID, nodeUploadKey(in.RequestID), fingerprint); e != nil {
			return e
		}
		actual, fp, e := loadNodeUpload(ctx, tx, owner, projectID, in.RequestID)
		if e != nil {
			return e
		}
		readBack, _ := json.Marshal(actual)
		if fp != fingerprint || !bytes.Equal(readBack, result) {
			return nodeUploadConflict()
		}
		return nil
	})
}
func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
