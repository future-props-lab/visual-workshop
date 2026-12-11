package project

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

type SegmentConnectionScope struct {
	Purpose  string   `json:"purpose"`
	Projects []string `json:"project_ids"`
	AllowNew bool     `json:"allow_new"`
}

func DecodeSegmentConnectionScope(raw json.RawMessage) (s SegmentConnectionScope, e error) {
	bad := func() (SegmentConnectionScope, error) {
		return s, fault.New(422, "segment_connection_scope", "请选择明确的视觉目标或允许创建新项目")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	var extra any
	if d.Decode(&s) != nil || d.Decode(&extra) != io.EOF || s.Purpose != "video.segment-handoff" || s.Projects == nil || len(s.Projects) > 100 || (len(s.Projects) == 0 && !s.AllowNew) {
		return bad()
	}
	ids := regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	seen := map[string]bool{}
	for _, id := range s.Projects {
		if !ids.MatchString(id) || seen[id] {
			return bad()
		}
		seen[id] = true
	}
	slices.Sort(s.Projects)
	return s, nil
}

func (s SegmentConnectionScope) Allows(target protocol.SegmentTarget) bool {
	if target.NewTitle != nil {
		return s.AllowNew
	}
	return slices.Contains(s.Projects, target.Project)
}
