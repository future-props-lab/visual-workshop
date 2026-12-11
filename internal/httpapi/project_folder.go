package httpapi

import (
	"context"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/process"
	"net/http"
	"time"
)

type ProjectFolderSource interface {
	VisualProjectFolder(context.Context, string, string) (string, error)
}

type ProjectFolder struct{ Folders ProjectFolderSource }

func (a ProjectFolder) Install(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/visual-workshop/projects/{project}/open-folder", endpoint(func(w http.ResponseWriter, r *http.Request) error {
		actor, err := apphost.Current(r.Context())
		if err != nil {
			return err
		}
		if actor.Actor.AuthKind != "session" {
			return fault.New(403, "browser_session_required", "打开文件夹必须使用浏览器 Session")
		}
		if !actor.Actor.Local {
			return fault.New(403, "local_access_required", "请从本机网站入口打开文件夹")
		}
		folder, err := a.Folders.VisualProjectFolder(r.Context(), actor.OwnerID, r.PathValue("project"))
		if err != nil {
			return err
		}
		if err := actor.Refresh(r.Context()); err != nil {
			return err
		}
		if _, err := process.Run(r.Context(), process.Options{Executable: "/usr/bin/open", Args: []string{"--", folder}, Env: []string{"PATH=/usr/bin:/bin"}, Timeout: 10 * time.Second, MaxStdout: 4096}); err != nil {
			return fault.New(503, "folder_open_unavailable", "本机文件管理器连接不可用")
		}
		jsonio.Write(w, 200, map[string]bool{"opened": true})
		return nil
	}))
}
