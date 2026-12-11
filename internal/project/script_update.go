package project

import (
	"bytes"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
)

// SettingRef is the project definition snapshot used to hydrate script text.
type SettingRef struct {
	Title  string
	Kind   string
	CardID *string
}

func units(value string) int {
	return len(utf16.Encode([]rune(value)))
}

func splitPair(src []uint16, index int) bool {
	return index > 0 && index < len(src) && src[index-1] >= 0xD800 && src[index-1] <= 0xDBFF && src[index] >= 0xDC00 && src[index] <= 0xDFFF
}

func cut(value string, start, end int) (string, error) {
	src := utf16.Encode([]rune(value))
	if end < 0 {
		end = len(src)
	}
	if start < 0 || end < start || end > len(src) || splitPair(src, start) || splitPair(src, end) {
		return "", fault.New(422, "visual_setting_mention", "正文标签不能拆分 Unicode 字符")
	}
	return string(utf16.Decode(src[start:end])), nil
}

type scriptMention struct {
	ID    string
	Start int
	End   int
}

func number(value any) (int, bool) {
	switch v := value.(type) {
	case float64:
		if v < 0 || v != float64(int(v)) {
			return 0, false
		}
		return int(v), true
	case int:
		if v < 0 {
			return 0, false
		}
		return v, true
	}
	return 0, false
}

func mentionsOf(block map[string]any) ([]scriptMention, error) {
	raw, _ := block["mentions"].([]any)
	out := make([]scriptMention, 0, len(raw))
	for _, item := range raw {
		value, _ := item.(map[string]any)
		id, _ := value["setting_id"].(string)
		start, okStart := number(value["start"])
		end, okEnd := number(value["end"])
		if id == "" || !okStart || !okEnd {
			return nil, fault.New(422, "visual_setting_mention", "正文设定标签无效")
		}
		out = append(out, scriptMention{ID: id, Start: start, End: end})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out, nil
}

func mentionJSON(mentions []scriptMention) []any {
	out := make([]any, 0, len(mentions))
	for _, m := range mentions {
		out = append(out, map[string]any{"setting_id": m.ID, "start": m.Start, "end": m.End})
	}
	return out
}

// rewriteMentions replaces only identified tokens; ordinary prose stays as is.
func rewriteMentions(block map[string]any, settings map[string]SettingRef) error {
	mentions, err := mentionsOf(block)
	if err != nil || len(mentions) == 0 {
		return err
	}
	text, _ := block["text"].(string)
	cursor := 0
	var result strings.Builder
	next := make([]scriptMention, 0, len(mentions))
	for _, mention := range mentions {
		if mention.Start < cursor || mention.End <= mention.Start || mention.End > units(text) {
			return fault.New(422, "visual_setting_mention", "正文设定标签范围无效")
		}
		setting, ok := settings[mention.ID]
		if !ok {
			return fault.New(422, "visual_setting_reference", "正文引用的项目设定不存在")
		}
		head, err := cut(text, cursor, mention.Start)
		if err != nil {
			return err
		}
		result.WriteString(head)
		start := units(result.String())
		result.WriteString(setting.Title)
		next = append(next, scriptMention{ID: mention.ID, Start: start, End: units(result.String())})
		cursor = mention.End
	}
	tail, err := cut(text, cursor, -1)
	if err != nil {
		return err
	}
	result.WriteString(tail)
	block["text"] = result.String()
	block["mentions"] = mentionJSON(next)
	return nil
}

var speakerPrefix = regexp.MustCompile(`^(\s*)([^：:\r\n]{1,120})([：:])([ \t]*)`)
var speakerBase = regexp.MustCompile(`[（(].*$`)

// rewriteSpeaker follows the linked card title and keeps dialogue prefixes in
// sync. Dialogue and monologue blocks may only bind project characters.
func rewriteSpeaker(block map[string]any, settings map[string]SettingRef) error {
	id, _ := block["speaker_setting_id"].(string)
	if id == "" {
		return nil
	}
	setting, ok := settings[id]
	kind, _ := block["kind"].(string)
	if kind != "dialogue" && kind != "monologue" {
		return fault.New(422, "visual_script_speaker", "对白和内心独白只能绑定本项目角色")
	}
	if !ok || setting.Kind != "character" {
		return fault.New(422, "visual_script_speaker", "对白和内心独白只能绑定本项目角色")
	}
	text, _ := block["text"].(string)
	old, _ := block["speaker_name"].(string)
	match := speakerPrefix.FindStringSubmatchIndex(text)
	if old != "" && old != setting.Title && match != nil {
		prefixName := text[match[4]:match[5]]
		trimmed := strings.TrimSpace(prefixName)
		base := strings.TrimSpace(speakerBase.ReplaceAllString(prefixName, ""))
		if trimmed == old || base == old {
			before := units(text[:match[1]])
			next := text[match[2]:match[4]] + strings.Replace(prefixName, old, setting.Title, 1) + text[match[6]:match[7]] + text[match[8]:match[9]]
			shift := units(next) - before
			block["text"] = next + text[match[1]:]
			if mentions, err := mentionsOf(block); err == nil && len(mentions) > 0 {
				kept := make([]scriptMention, 0, len(mentions))
				for _, m := range mentions {
					if m.Start >= before {
						m.Start += shift
						m.End += shift
					}
					kept = append(kept, m)
				}
				block["mentions"] = mentionJSON(kept)
			}
		}
	}
	block["speaker_name"] = setting.Title
	if setting.CardID != nil {
		block["speaker_card_id"] = *setting.CardID
	} else {
		block["speaker_card_id"] = nil
	}
	return nil
}

type ScriptCardReference struct {
	ID   string
	Kind string
}

func idsOf(value any, kind string, out []ScriptCardReference) []ScriptCardReference {
	ids, _ := value.([]any)
	for _, item := range ids {
		if id, _ := item.(string); id != "" {
			out = append(out, ScriptCardReference{ID: id, Kind: kind})
		}
	}
	return out
}

// ScriptCards lists every account-card reference in a script document.
func ScriptCards(episodes json.RawMessage) []ScriptCardReference {
	var list []map[string]any
	if len(episodes) == 0 || json.Unmarshal(episodes, &list) != nil {
		return nil
	}
	out := []ScriptCardReference{}
	walkScript(list, func(scene map[string]any) {
		if id, _ := scene["scene_card_id"].(string); id != "" {
			out = append(out, ScriptCardReference{ID: id, Kind: "scene"})
		}
		out = idsOf(scene["character_card_ids"], "character", out)
		out = idsOf(scene["prop_card_ids"], "prop", out)
	}, func(block map[string]any) {
		if id, _ := block["speaker_card_id"].(string); id != "" {
			out = append(out, ScriptCardReference{ID: id, Kind: "character"})
		}
	})
	return out
}

func walkScript(episodes []map[string]any, scene func(map[string]any), block func(map[string]any)) {
	for _, episode := range episodes {
		scenes, _ := episode["scenes"].([]any)
		for _, rawScene := range scenes {
			current, _ := rawScene.(map[string]any)
			if current == nil {
				continue
			}
			scene(current)
			shots, _ := current["shots"].([]any)
			for _, rawShot := range shots {
				shot, _ := rawShot.(map[string]any)
				blocks, _ := shot["blocks"].([]any)
				for _, rawBlock := range blocks {
					if item, _ := rawBlock.(map[string]any); item != nil {
						block(item)
					}
				}
			}
		}
	}
}

// NormalizeScript validates the editor document, resolves project settings and
// removes the derived full text before it is stored.
func NormalizeScript(episodes json.RawMessage, settings map[string]SettingRef) (json.RawMessage, error) {
	var list []map[string]any
	if len(episodes) == 0 || bytes.Equal(bytes.TrimSpace(episodes), []byte("null")) {
		return json.RawMessage("[]"), nil
	}
	if json.Unmarshal(episodes, &list) != nil {
		return nil, fault.New(422, "script_invalid", "剧本结构无效")
	}
	var failure error
	walkScript(list, func(map[string]any) {}, func(block map[string]any) {
		if failure != nil {
			return
		}
		if err := rewriteSpeaker(block, settings); err != nil {
			failure = err
			return
		}
		failure = rewriteMentions(block, settings)
	})
	if failure != nil {
		return nil, failure
	}
	for _, episode := range list {
		scenes, _ := episode["scenes"].([]any)
		for _, rawScene := range scenes {
			scene, _ := rawScene.(map[string]any)
			shots, _ := scene["shots"].([]any)
			for _, rawShot := range shots {
				shot, _ := rawShot.(map[string]any)
				delete(shot, "text")
			}
		}
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

// ValidateScriptSettings ensures every manual setting reference belongs to the
// project before block text is rewritten.
func ValidateScriptSettings(episodes json.RawMessage, settings map[string]SettingRef) error {
	var list []map[string]any
	if len(episodes) == 0 || json.Unmarshal(episodes, &list) != nil {
		return fault.New(422, "script_invalid", "剧本结构无效")
	}
	for _, episode := range list {
		scenes, _ := episode["scenes"].([]any)
		for _, rawScene := range scenes {
			scene, _ := rawScene.(map[string]any)
			shots, _ := scene["shots"].([]any)
			for _, rawShot := range shots {
				shot, _ := rawShot.(map[string]any)
				ids, _ := shot["setting_ids"].([]any)
				for _, item := range ids {
					id, _ := item.(string)
					if _, ok := settings[id]; id != "" && !ok {
						return fault.New(422, "visual_setting_reference", "镜头引用的项目设定不存在或不属于当前项目")
					}
				}
			}
		}
	}
	return nil
}

// ScriptUpdateInput is the editor's revision-checked document write.
type ScriptUpdateInput struct {
	Episodes json.RawMessage   `json:"episodes"`
	Expected *jsonio.Integer64 `json:"expected_revision"`
}

// RewriteScriptSettings hydrates only blocks that reference the changed project
// settings and returns whether any stored text changed.
func RewriteScriptSettings(episodes json.RawMessage, settings map[string]SettingRef, changed map[string]bool) (json.RawMessage, bool, error) {
	var list []map[string]any
	if len(episodes) == 0 {
		return episodes, false, nil
	}
	if json.Unmarshal(episodes, &list) != nil {
		return nil, false, fault.New(422, "script_invalid", "剧本结构无效")
	}
	used := false
	var failure error
	walkScript(list, func(map[string]any) {}, func(block map[string]any) {
		if failure != nil {
			return
		}
		if id, _ := block["speaker_setting_id"].(string); id != "" && changed[id] {
			if err := rewriteSpeaker(block, settings); err != nil {
				failure = err
				return
			}
			used = true
		}
		mentions, err := mentionsOf(block)
		if err != nil {
			failure = err
			return
		}
		for _, m := range mentions {
			if changed[m.ID] {
				if err := rewriteMentions(block, settings); err != nil {
					failure = err
				}
				used = true
				return
			}
		}
	})
	if failure != nil {
		return nil, false, failure
	}
	if !used {
		return episodes, false, nil
	}
	for _, episode := range list {
		scenes, _ := episode["scenes"].([]any)
		for _, rawScene := range scenes {
			scene, _ := rawScene.(map[string]any)
			shots, _ := scene["shots"].([]any)
			for _, rawShot := range shots {
				shot, _ := rawShot.(map[string]any)
				delete(shot, "text")
			}
		}
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return nil, false, err
	}
	return raw, true, nil
}
