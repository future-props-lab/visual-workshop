package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/future-props-lab/visual-workshop/internal/storage"
)

func CanonicalSegmentConnection(in apphost.ConnectionApproval) (apphost.ConnectionApproval, error) {
	if in.SourceApplication != "dsh-video-editor" {
		return in, fault.New(422, "segment_connection_scope", "此连接仅接收剪辑工坊分段")
	}
	scope, e := project.DecodeSegmentConnectionScope(in.Scope)
	if e != nil {
		return in, e
	}
	in.Scope, e = json.Marshal(scope)
	return in, e
}

type SegmentRepository interface {
	Targets(context.Context, apphost.ConnectedAccount) ([]map[string]any, error)
	Target(context.Context, apphost.ConnectedAccount, string) (map[string]any, error)
	Stage(context.Context, apphost.ConnectedAccount, protocol.SegmentHandoff, protocol.SegmentManifest, int, *os.File) (assets.VisualSegmentBatch, error)
	Prepare(context.Context, apphost.ConnectedAccount, protocol.SegmentHandoff) (storage.SegmentReceipt, error)
	Commit(context.Context, apphost.ConnectedAccount, protocol.SegmentHandoff) (storage.SegmentReceipt, error)
	Abort(context.Context, apphost.ConnectedAccount, protocol.SegmentHandoff) (storage.SegmentReceipt, error)
	Status(context.Context, apphost.ConnectedAccount, protocol.SegmentHandoff) (storage.SegmentReceipt, error)
}
type SegmentHandoffs struct {
	Connections *apphost.ApplicationConnections
	Editors     *apphost.EditorBarrier
	Records     SegmentRepository
	Root        string
}

func segmentWireScope(r *http.Request, scope protocol.SegmentHandoff) error {
	digest, e := scope.Digest()
	if e != nil {
		return e
	}
	if scope.Task != r.PathValue("task") || digest != r.PathValue("digest") {
		return fault.New(409, "segment_handoff_conflict", "分段请求路径与完整范围摘要不符")
	}
	return nil
}
func segmentHeader(r *http.Request, name string) ([]byte, error) {
	raw := r.Header.Get(name)
	if len(r.Header.Values(name)) != 1 || len(raw) > 350000 {
		return nil, fault.New(422, "segment_handoff_invalid", "分段描述头无效或超过大小限制")
	}
	decoded, e := base64.RawURLEncoding.DecodeString(raw)
	if e != nil || len(decoded) > 256<<10 {
		return nil, fault.New(422, "segment_handoff_invalid", "分段描述头编码无效")
	}
	return decoded, nil
}
func (a SegmentHandoffs) Install(mux *http.ServeMux) {
	a.Connections.Install(mux)
	install := func(pattern string, readOnly bool, handle func(http.ResponseWriter, *http.Request, apphost.ConnectedAccount) error) {
		mux.HandleFunc(pattern, endpoint(func(w http.ResponseWriter, r *http.Request) error {
			p, e := a.Connections.Authenticate(r)
			if e != nil {
				return e
			}
			done, e := a.Editors.AdmitConnection(r.Context(), p, readOnly)
			if e != nil {
				return e
			}
			defer done()
			if !readOnly {
				release, e := a.Connections.AdmitIncoming(r.Context())
				if e != nil {
					return e
				}
				defer release()
			}
			w.Header().Set("Cache-Control", "no-store")
			return handle(w, r, p)
		}))
	}
	install("GET /_internal/v1/video-segment-targets", true, func(w http.ResponseWriter, r *http.Request, p apphost.ConnectedAccount) error {
		out, e := a.Records.Targets(r.Context(), p)
		if e != nil {
			return e
		}
		jsonio.Write(w, 200, map[string]any{"items": out})
		return nil
	})
	install("GET /_internal/v1/video-segment-targets/{project}", true, func(w http.ResponseWriter, r *http.Request, p apphost.ConnectedAccount) error {
		out, e := a.Records.Target(r.Context(), p, r.PathValue("project"))
		if e != nil {
			return e
		}
		jsonio.Write(w, 200, out)
		return nil
	})
	// Readonly status has a fixed route so it remains available during a save barrier.
	install("POST /_internal/v1/video-segment-handoffs/{task}/{digest}/status", true, func(w http.ResponseWriter, r *http.Request, p apphost.ConnectedAccount) error {
		return a.operation(w, r, p, "status")
	})
	install("POST /_internal/v1/video-segment-handoffs/{task}/{digest}/{operation}", false, func(w http.ResponseWriter, r *http.Request, p apphost.ConnectedAccount) error {
		return a.operation(w, r, p, r.PathValue("operation"))
	})
	install("POST /_internal/v1/visual-segment-handoffs/{task}/{digest}/files/{ordinal}", false, func(w http.ResponseWriter, r *http.Request, p apphost.ConnectedAccount) error {
		if r.Header.Get("Content-Type") != "video/mp4" {
			return fault.New(415, "segment_media_type", "分段 body 必须为 MP4 原字节")
		}
		raw, e := segmentHeader(r, "X-FPL-Segment-Scope")
		if e != nil {
			return e
		}
		scope, e := protocol.DecodeSegmentHandoff(raw)
		if e != nil {
			return e
		}
		if e = segmentWireScope(r, scope); e != nil {
			return e
		}
		raw, e = segmentHeader(r, "X-FPL-Segment-Manifest")
		if e != nil {
			return e
		}
		var manifest protocol.SegmentManifest
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		var extra any
		if d.Decode(&manifest) != nil || d.Decode(&extra) != io.EOF {
			return fault.New(422, "segment_handoff_invalid", "分段清单无效")
		}
		hash, e := manifest.Digest()
		if e != nil {
			return e
		}
		if hash != scope.ManifestSHA {
			return fault.New(409, "segment_handoff_conflict", "分段清单摘要不符")
		}
		if e = scope.ValidateManifest(manifest); e != nil {
			return e
		}
		access, e := project.DecodeSegmentConnectionScope(p.Scope)
		if e != nil {
			return e
		}
		if !access.Allows(scope.Target) {
			return fault.New(403, "segment_connection_scope", "目标不在批准的连接范围内")
		}

		index, e := strconv.Atoi(r.PathValue("ordinal"))
		if e != nil || strconv.Itoa(index) != r.PathValue("ordinal") || index < 0 || index >= len(manifest.Files) {
			return fault.New(422, "segment_handoff_invalid", "分段文件序号无效")
		}
		size := manifest.Files[index].Bytes
		if r.ContentLength != size {
			return fault.New(422, "segment_original_changed", "分段长度与冻结清单不符")
		}
		file, e := os.CreateTemp(a.Root, ".segment-incoming-*")
		if e != nil {
			return e
		}
		defer file.Close()
		if e = os.Remove(file.Name()); e != nil {
			return e
		}
		body := http.MaxBytesReader(w, r.Body, size)
		n, e := io.Copy(file, body)
		if e != nil {
			return e
		}
		if n != size {
			return fault.New(422, "segment_original_changed", "分段接收长度变化")
		}
		if e = file.Sync(); e != nil {
			return e
		}
		out, e := a.Records.Stage(r.Context(), p, scope, manifest, index, file)
		if e != nil {
			return e
		}
		if e = p.Refresh(r.Context()); e != nil {
			return e
		}
		jsonio.Write(w, 200, out)
		return nil
	})
}
func (a SegmentHandoffs) operation(w http.ResponseWriter, r *http.Request, p apphost.ConnectedAccount, operation string) error {
	raw, e := jsonio.Decode[json.RawMessage](w, r, 256<<10)
	if e != nil {
		return e
	}
	scope, e := protocol.DecodeSegmentHandoff(raw)
	if e != nil {
		return e
	}
	if e = segmentWireScope(r, scope); e != nil {
		return e
	}
	var out storage.SegmentReceipt
	switch operation {
	case "prepare":
		out, e = a.Records.Prepare(r.Context(), p, scope)
	case "commit":
		out, e = a.Records.Commit(r.Context(), p, scope)
	case "abort":
		out, e = a.Records.Abort(r.Context(), p, scope)
	case "status":
		out, e = a.Records.Status(r.Context(), p, scope)
	default:
		return fault.New(422, "segment_handoff_operation", "未声明的分段交接操作")
	}
	if e != nil {
		return e
	}
	if e = p.Refresh(r.Context()); e != nil {
		return e
	}
	jsonio.Write(w, 200, out)
	return nil
}
