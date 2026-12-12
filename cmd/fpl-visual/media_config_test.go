package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediarender"
)

func TestVisualRefusesReadyWhenPreviewEngineConfigurationIsMissing(t *testing.T) {
	if _, err := mediarender.RequireEnvironment(func(string) string { return "" }); err == nil {
		t.Fatal("unconfigured preview process was admitted")
	}
	root := t.TempDir()
	python, script, ffmpeg := filepath.Join(root, "python"), filepath.Join(root, "engine.py"), filepath.Join(root, "ffmpeg")
	ffprobe := filepath.Join(root, "ffprobe")
	for _, path := range []string{python, script, ffmpeg, ffprobe} {
		if err := os.WriteFile(path, []byte("synthetic metadata fixture"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	env := map[string]string{"FPL_MEDIA_ENGINE_PYTHON": python, "FPL_MEDIA_ENGINE_SCRIPT": script, "FPL_MEDIA_ENGINE_TOOL_DIRECTORY": root}
	read := func(key string) string { return env[key] }
	if _, err := mediarender.RequireEnvironment(read); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"FPL_MEDIA_ENGINE_PYTHON", "FPL_MEDIA_ENGINE_SCRIPT", "FPL_MEDIA_ENGINE_TOOL_DIRECTORY"} {
		old := env[key]
		env[key] = "relative"
		if _, err := mediarender.RequireEnvironment(read); err == nil {
			t.Fatal("relative deployment path accepted", key)
		}
		env[key] = old
	}
	os.Remove(ffprobe)
	if _, err := mediarender.RequireEnvironment(read); err == nil {
		t.Fatal("missing metadata tool advertised ready")
	}
	os.WriteFile(ffprobe, []byte("synthetic metadata fixture"), 0700)
	os.Chmod(ffmpeg, 0600)
	if _, err := mediarender.RequireEnvironment(read); err == nil {
		t.Fatal("unusable video cover tool advertised ready")
	}
}
