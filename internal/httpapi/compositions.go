package httpapi

import (
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"

	"net/http"
)

type Compositions struct{}

func (Compositions) Install(mux *http.ServeMux) {
	for _, path := range []string{
		"POST /v1/visual-workshop/projects/{project}/image-compositions",
		"POST /v1/visual-workshop/generation-batches/{batch}/retry-composition",
	} {
		mux.HandleFunc(path, endpoint(func(w http.ResponseWriter, r *http.Request) error {
			if _, err := apphost.Current(r.Context()); err != nil {
				return err
			}
			return fault.New(503, "generation_composite_unavailable", "宫格合图发布尚未连接；没有提交模型任务")
		}))
	}
}
