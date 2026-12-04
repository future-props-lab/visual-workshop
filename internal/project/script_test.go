package project

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestScriptSplittingMatchesSourceIncludingStableIDsAndUnicode(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-script-blocks.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Shot   string `json:"shot_id"`
		Text   string `json:"text"`
		Blocks []any  `json:"blocks"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for index, item := range cases {
		actual, err := SplitScriptText(item.Text, item.Shot)
		if err != nil || !reflect.DeepEqual(actual, item.Blocks) {
			t.Fatalf("source script split %d differs: %v", index, err)
		}
	}
}
