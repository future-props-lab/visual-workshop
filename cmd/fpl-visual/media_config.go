package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediarender"
)

// Visual always displays image references and video covers. Opening its stores
// must not claim readiness if the normal launcher omitted installed engines.
func configuredPreviewRenderer(environment func(string) string) (*mediarender.Renderer, error) {
	python, script, tools := environment("FPL_MEDIA_ENGINE_PYTHON"), environment("FPL_MEDIA_ENGINE_SCRIPT"), environment("FPL_MEDIA_ENGINE_TOOL_DIRECTORY")
	for _, item := range []struct {
		path       string
		executable bool
	}{{python, true}, {script, false}, {filepath.Join(tools, "ffmpeg"), true}, {filepath.Join(tools, "ffprobe"), true}} {
		if !filepath.IsAbs(item.path) {
			return nil, fmt.Errorf("图片与视频预览配置缺失；请通过应用正常启动入口加载已安装引擎")
		}
		info, err := os.Stat(item.path)
		if err != nil || !info.Mode().IsRegular() || item.executable && info.Mode().Perm()&0111 == 0 {
			return nil, fmt.Errorf("图片与视频预览引擎不可用；请检查已安装的引擎配置")
		}
	}
	image := mediarender.PythonEngine{Python: python, Script: script}
	return mediarender.NewWithVideo(image, mediarender.VideoEngine{FFmpeg: filepath.Join(tools, "ffmpeg"), Encoder: image}), nil
}
