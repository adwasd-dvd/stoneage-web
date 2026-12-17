package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sa/server/internal/world"
	"strings"
	"testing"
)

func TestGuideQuery(t *testing.T) {
	root := t.TempDir()
	docs := map[string]string{"STONEAGE_AI_RESIDENT_GUIDE": "# 骑乘\n练习骑乘\n# GM指令\n骑乘隐藏段", "STONEAGE_AI_RESIDENT_SCRIPT_GUIDE": "# 去乌鲁力\n旅程起点"}
	paths := map[string]string{}
	for key, doc := range docs {
		paths[key] = filepath.Join(root, key)
		if err := os.WriteFile(paths[key], []byte(doc), 0600); err != nil {
			t.Fatal(err)
		}
	}
	lookup := func(k string) string { return paths[k] }
	for _, tt := range []struct{ q, source, text string }{
		{"宠物转生怎么做", "本版内置攻略", "精灵王"},
		{"能不做任务再拿玛雷菲雅吗", "本版内置攻略", "24818"},
		{"四大精灵洞窟", "本版内置攻略", "碧青"},
		{"骑乘", "玩家资料库", "练习骑乘"},
		{"去乌鲁力", "旧版脚本攻略", "旅程起点"},
		{"乌鲁力办证", "本版内置攻略", "樵夫巴尔"},
		{"从未收录的问题", "", ""},
	} {
		var buf bytes.Buffer
		if err := query([]string{tt.q}, lookup, &buf); err != nil {
			t.Fatal(err)
		}
		var result struct {
			Sources []string
			Hits    []world.GuideHit
		}
		if err := json.Unmarshal(buf.Bytes(), &result); err != nil || len(result.Sources) != 3 || result.Hits == nil || strings.Contains(buf.String(), "隐藏段") {
			t.Fatalf("%s: %v", buf.String(), err)
		}
		if tt.source == "" {
			if len(result.Hits) > 0 {
				t.Fatal(result)
			}
			continue
		}
		if len(result.Hits) == 0 || result.Hits[0].Source != tt.source || !strings.Contains(result.Hits[0].Excerpt, tt.text) {
			t.Fatalf("%s: %v", tt.q, result)
		}
	}
	var out bytes.Buffer
	if query(nil, lookup, &out) == nil || query([]string{"骑乘"}, func(string) string { return filepath.Join(root, "missing") }, &out) == nil || out.Len() != 0 {
		t.Fatal("missing question or unreadable reference must not look like a valid answer")
	}
}
