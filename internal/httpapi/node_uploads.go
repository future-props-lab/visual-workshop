package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sourcevalue"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

type NodeUploadService interface {
	Material(context.Context, string, string, project.MaterialUpload, func(context.Context) error) (project.Canvas, error)
	Status(context.Context, string, string, string, func(context.Context) error) (project.MaterialUploadStatus, error)
}
type NodeUploads struct{ Service NodeUploadService }

func (api NodeUploads) Install(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/visual-workshop/projects/{project}/node-uploads", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, e := apphost.Current(r.Context())
		if e != nil {
			return e
		}
		if !slices.Contains(actor.Actor.Scopes, "studio:write") {
			return fault.New(403, "forbidden", "当前授权不能上传画布素材")
		}
		if api.Service == nil {
			return fault.New(503, "visual_upload_unavailable", "画布上传提供方尚未连接")
		}
		r.Body = http.MaxBytesReader(w, r.Body, (200<<20)+(1<<20))
		if e = r.ParseMultipartForm(1 << 20); e != nil {
			var limit *http.MaxBytesError
			if errors.As(e, &limit) {
				return fault.New(413, "file_too_large", "上传文件超过大小限制")
			}
			return fault.New(422, "validation_error", "上传文件缺失、过大或表单无效")
		}
		defer r.MultipartForm.RemoveAll()
		field := func(name string) (string, error) {
			v := r.MultipartForm.Value[name]
			if len(v) > 1 {
				return "", fault.New(422, "validation_error", "上传字段不能重复")
			}
			if len(v) == 0 {
				return "", nil
			}
			return v[0], nil
		}
		previs, e := field("previs")
		if e != nil {
			return e
		}
		if previs != "" {
			return fault.New(503, "previs_publication_unavailable", "预演发布需独立回执；本入口尚未迁入该协议")
		}
		value, e := field("expected_revision")
		if e != nil {
			return e
		}
		integer, ok := sourcevalue.Integer(value)
		var revision int64
		if ok {
			revision, e = integer.Int64()
		}
		if !ok || e != nil || revision < 0 {
			return fault.New(422, "validation_error", "需要非负的画布版本")
		}
		coordinate := func(name string) (float64, error) {
			v, e := field(name)
			if e != nil {
				return 0, e
			}
			if v == "" {
				return 0, nil
			}
			n, e := strconv.ParseFloat(v, 64)
			if e != nil {
				return 0, fault.New(422, "validation_error", "上传位置无效")
			}
			return n, nil
		}
		x, e := coordinate("x")
		if e != nil {
			return e
		}
		y, e := coordinate("y")
		if e != nil {
			return e
		}
		category, e := field("category_id")
		if e != nil {
			return e
		}
		group, e := field("group")
		if e != nil {
			return e
		}
		parts := r.MultipartForm.File["file"]
		if len(parts) != 1 {
			return fault.New(422, "validation_error", "需要一份上传文件")
		}
		f, e := parts[0].Open()
		if e != nil {
			return e
		}
		defer f.Close()
		request := r.Header.Get("X-FPL-Operation-ID")
		if request == "" {
			request = uuid.NewString()
		}
		w.Header().Set("X-FPL-Operation-ID", request)
		out, e := api.Service.Material(r.Context(), actor.OwnerID, r.PathValue("project"), project.MaterialUpload{RequestID: request, Filename: parts[0].Filename, MIME: parts[0].Header.Get("Content-Type"), Expected: int64(revision), X: x, Y: y, CategoryID: category, Group: group, Source: f, ByteSize: parts[0].Size}, actor.Refresh)
		if e != nil {
			return e
		}
		if e = actor.Refresh(r.Context()); e != nil {
			return e
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
	mux.HandleFunc("GET /v1/visual-workshop/projects/{project}/node-uploads/{request}", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, e := apphost.Current(r.Context())
		if e != nil {
			return e
		}
		if !slices.Contains(actor.Actor.Scopes, "studio:private_read") {
			return fault.New(403, "forbidden", "当前授权不能读取上传回执")
		}
		if api.Service == nil {
			return fault.New(503, "visual_upload_unavailable", "画布上传提供方尚未连接")
		}
		out, e := api.Service.Status(r.Context(), actor.OwnerID, r.PathValue("project"), r.PathValue("request"), actor.Refresh)
		if e != nil {
			return e
		}
		if e = actor.Refresh(r.Context()); e != nil {
			return e
		}
		jsonio.Write(w, 200, out)
		return nil
	}))
}
