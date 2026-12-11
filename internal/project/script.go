package project

import (
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/google/uuid"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var speaker = regexp.MustCompile(`^\s*([^：:\r\n]{1,24})[：:]`)
var monologue = regexp.MustCompile(`(?i)[（(](内心独白|内心|心声|OS)[）)]`)
var speakerSuffix = regexp.MustCompile(`[（(].*$`)

func splitLines(value string) []string {
	lines := []string{}
	start := 0
	for offset, r := range value {
		if strings.ContainsRune("\n\r\v\f\u001c\u001d\u001e\u0085\u2028\u2029", r) {
			end := offset + utf8.RuneLen(r)
			if r == '\r' && end < len(value) && value[end] == '\n' {
				continue
			}
			lines = append(lines, value[start:end])
			start = end
		}
	}
	if start < len(value) {
		lines = append(lines, value[start:])
	}
	return lines
}
func SplitScriptText(value, shot string) ([]any, error) {
	namespace, err := uuid.Parse(shot)
	if err != nil {
		return nil, fault.New(422, "script_invalid", "镜头标识无效")
	}
	out := []any{}
	for index, line := range splitLines(value) {
		body := strings.TrimRight(line, "\r\n")
		separator := line[len(body):]
		if len(out) == 200 {
			last := out[len(out)-1].(map[string]any)
			last["text"] = last["text"].(string) + last["separator"].(string) + line
			last["separator"] = ""
			last["kind"] = "narrative"
			last["speaker_name"] = ""
			continue
		}
		if strings.Trim(body, " \t") == "" && len(out) > 0 {
			last := out[len(out)-1].(map[string]any)
			last["separator"] = last["separator"].(string) + body + separator
			continue
		}
		kind, name := "narrative", ""
		if match := speaker.FindStringSubmatch(textutil.Trim(body)); match != nil {
			label := textutil.Trim(match[1])
			switch label {
			case "声音", "音效", "环境声":
				kind = "sound"
			case "音乐", "背景音乐", "配乐", "BGM":
				kind = "music"
			case "画面", "叙述", "旁白", "动作", "结尾", "说明", "镜头":
			default:
				kind = "dialogue"
				if monologue.MatchString(label) {
					kind = "monologue"
				}
				name = speakerSuffix.ReplaceAllString(label, "")
			}
		}
		out = append(out, map[string]any{"id": uuid.NewSHA1(namespace, []byte("block:"+strconv.Itoa(index))).String(), "kind": kind, "text": body, "separator": separator, "speaker_name": name})
	}
	return out, nil
}

// ScriptProjection reconstructs the old computed shot text without storing a
// second mutable body or dropping legacy plain-text shots.
func ScriptProjection(episodes []any) error {
	for _, episodeValue := range episodes {
		episode, ok := episodeValue.(map[string]any)
		if !ok {
			return fault.New(422, "script_invalid", "剧集结构无效")
		}
		if name, ok := episode["title"].(string); ok {
			episode["title"] = textutil.Trim(name)
		}
		scenes, _ := episode["scenes"].([]any)
		for _, sceneValue := range scenes {
			scene, ok := sceneValue.(map[string]any)
			if !ok {
				return fault.New(422, "script_invalid", "场景结构无效")
			}
			if name, ok := scene["title"].(string); ok {
				scene["title"] = textutil.Trim(name)
			}
			shots, _ := scene["shots"].([]any)
			for _, shotValue := range shots {
				shot, ok := shotValue.(map[string]any)
				if !ok {
					return fault.New(422, "script_invalid", "镜头结构无效")
				}
				if name, ok := shot["title"].(string); ok {
					shot["title"] = textutil.Trim(name)
				}
				blockValue, present := shot["blocks"]
				blocks, validBlocks := blockValue.([]any)
				if present && !validBlocks {
					return fault.New(422, "script_invalid", "镜头段落结构无效")
				}
				if !present && shot["text"] != nil {
					plain, ok := shot["text"].(string)
					id, valid := shot["id"].(string)
					if !ok || !valid {
						return fault.New(422, "script_invalid", "镜头正文无效")
					}
					var err error
					blocks, err = SplitScriptText(plain, id)
					if err != nil {
						return err
					}
					shot["blocks"] = blocks
				}
				var combined strings.Builder
				for _, blockValue := range blocks {
					block, ok := blockValue.(map[string]any)
					if !ok {
						return fault.New(422, "script_invalid", "段落结构无效")
					}
					plain, _ := block["text"].(string)
					separator, exists := block["separator"].(string)
					if !exists {
						separator = "\n\n"
					}
					combined.WriteString(plain)
					combined.WriteString(separator)
				}
				shot["text"] = combined.String()
			}
		}
	}
	return nil
}
