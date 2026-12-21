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
		{"#2400", "本版内置攻略", "参考单价 100 石币"},
		{"萨岛环岛怎么选线？", "本版内置攻略", "三龙任务走 C 线"},
		{"萨岛环岛C线怎么走？", "本版内置攻略", "13061"},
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

func TestDirectGuide(t *testing.T) {
	empty := func(string) string { return "" }
	var out bytes.Buffer
	for _, q := range []string{"已有79级玛蕾菲雅，下一步去哪里？作为材料的这只用掉以后，还能不做任务再拿一只吗？", "我的二代MM已经79级了，准备给另一只宠物二转，去哪找谁、双方几级、什么会被消耗、转完能再领二代吗？", "能不做任务再拿玛雷菲雅吗", "四大精灵洞窟"} {
		out.Reset()
		if err := query([]string{"--answer", q}, empty, &out); err != nil {
			t.Fatal(err)
		}
		text := out.String()
		var b world.AIActorBrain
		hits := b.QueryGuide(q)
		if len(hits) == 0 {
			t.Fatal("missing hit")
		}
		var original, shown string
		for _, h := range hits {
			original += h.Excerpt
		}
		for _, line := range strings.Split(text, "\n") {
			if !strings.HasPrefix(line, "【") {
				shown += line
			}
		}
		if shown != original {
			t.Fatal("changed source", text)
		}
		if strings.Contains(q, "79级") {
			sections := strings.Split(text, "【")
			if len(sections) != 4 {
				t.Fatal(text)
			}
			for i, want := range [][]string{{"宠物转生", "人物至少80级", "目标宠至少80级", "31,28"}, {"免任务开包", "24800", "24818", "留一个宠位", "开包不补任务进度"}, {"二代任务重领", "人物转生", "火的守护", "绿珀石", "绿蓝红黄四种水晶石"}} {
				for _, v := range want {
					if !strings.Contains(sections[i+1], v) {
						t.Errorf("missing %s in %s", v, sections[i+1])
					}
				}
			}
		}
	}
	out.Reset()
	if query([]string{"--answer"}, empty, &out) == nil || out.Len() != 0 {
		t.Fatal("empty query")
	}
	if err := query([]string{"--answer", "从未收录的问题"}, empty, &out); err != nil || !strings.Contains(out.String(), "未命中") {
		t.Fatal(err, out.String())
	}
}

func TestGuideTravelCatalog(t *testing.T) {
	var buf bytes.Buffer
	noEnv := func(string) string { t.Fatal("public catalog must not open guide files"); return "" }
	if err := query([]string{"--catalog", "travel"}, noEnv, &buf); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Schema  string
		Records []world.TravelFact
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil || got.Schema != "stoneage.travel.v1" || len(got.Records) != 6 {
		t.Fatal(err, buf.String())
	}
	want := map[int]int{13061: 1000, 13062: 2000, 13070: 1400, 13072: 1300, 13045: 5000, 13065: 5000}
	for _, f := range got.Records {
		price := 2000
		if f.ItemID == 13045 {
			price = 7500
		}
		if f.Source != "8801-reference" || f.Group != (f.ItemID == 13045) || f.Destination != want[f.ItemID] || f.UnitGold != price || f.Seller == "" {
			t.Fatal(f)
		}
		delete(want, f.ItemID)
	}
	if len(want) != 0 || query([]string{"--catalog", "unknown"}, noEnv, &buf) == nil {
		t.Fatal("catalog")
	}
}

func TestGuideMaterialsCatalog(t *testing.T) {
	var buf bytes.Buffer
	if err := query([]string{"--catalog", "materials"}, nil, &buf); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Schema  string
		Records []world.MaterialFact
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil || got.Schema != "stoneage.materials.v1" || len(got.Records) != 1 {
		t.Fatal(buf.String())
	}
	f := got.Records[0]
	if f.Source != "8801-reference" || f.Example.Target != 3003 || !f.Example.Random || !f.Example.ConsumesInputs || len(f.Example.Inputs) != 3 || f.Example.Inputs[2] != 11950 || f.ItemID != 11950 || f.UnitGold != 26 || f.ShopFloor != 10408 || f.Route != "katan-well-merchant" || f.ReturnRoute != "katan-well-return" {
		t.Error(f)
	}
}

func TestGuideSOTCatalog(t *testing.T) {
	var out bytes.Buffer
	if err := query([]string{"--catalog", "sot"}, func(string) string { t.Fatal("unexpected source"); return "" }, &out); err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		Schema  string
		Records []world.IslandStopFact
	}
	if err := json.Unmarshal(out.Bytes(), &catalog); err != nil || catalog.Schema != "stoneage.sot.v1" || len(catalog.Records) != 28 {
		t.Fatal(err, out.String())
	}
	for i, r := range catalog.Records {
		step := i % 14
		if r.Line != []string{"C", "D"}[i/14] || r.Step != step || r.Floor <= 0 || r.Area == "" || step > 0 && r.Stone != 2574+step || step == 0 && (r.Stone != 0 || r.X != 33 || r.Y != 56 || r.Floor != 1000) || step == 13 && (r.Action != "领奖" || r.Floor != []int{1000, 2000}[i/14]) {
			t.Fatal(i, r)
		}
	}
}

func TestGuideStorage(t *testing.T) {
	var b bytes.Buffer
	if err := query([]string{"--catalog", "storage"}, func(string) string { panic("catalog read local files") }, &b); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Schema  string
		Records []world.StorageFact
	}
	if json.Unmarshal(b.Bytes(), &got) != nil || got.Schema != "stoneage.storage.v1" || len(got.Records) != 4 {
		t.Fatal(b.String())
	}
	for i, id := range []string{"pet-pool", "pet-depot", "item-pool", "item-depot"} {
		r := got.Records[i]
		if r.ID != id || r.MaxSlots != []int{15, 30, 30, 50}[i] || r.WithdrawGold != 0 || r.Scope != []string{"character", "humanAccount"}[i%2] {
			t.Fatal(r)
		}
	}
	if !strings.Contains(got.Records[0].Restrictions, "跟宠") {
		t.Fatal("missing pickup guide")
	}
	for question, want := range map[string]string{"跟宠怎么收回？": "右键", "寄放和仓库有什么区别？": "AI 居民只能用普通寄放", "宠物寄放多少钱": "人物等级乘 4", "道具仓库": "每件看柜台报价"} {
		b.Reset()
		if err := query([]string{"--answer", question}, func(string) string { return "" }, &b); err != nil || !strings.Contains(b.String(), want) {
			t.Fatal(err, b.String())
		}
	}
}

func TestGuideBrothers(t *testing.T) {
	var b bytes.Buffer
	if err := query([]string{"--catalog", "brothers"}, func(string) string { panic("catalog read environment") }, &b); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Schema  string
		Choose  int
		Records []world.BrothersFact
	}
	if json.Unmarshal(b.Bytes(), &got) != nil || got.Schema != "stoneage.brothers.v1" || got.Choose != 1 || len(got.Records) != 5 || got.Records[2].Pet != "扬奇洛斯" || got.Records[2].ReferenceHP != 10.485 {
		t.Fatal(b.String())
	}
}

func TestGuideJOT(t *testing.T) {
	var b bytes.Buffer
	if err := query([]string{"--catalog", "jot"}, func(string) string { panic("catalog read environment") }, &b); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Schema  string
		Records []world.JOTStopFact
	}
	if json.Unmarshal(b.Bytes(), &got) != nil || got.Schema != "stoneage.jot.v1" || len(got.Records) != 28 || got.Records[13].Floor != 4000 || got.Records[27].Floor != 3000 || strings.Contains(b.String(), "卡娜") || strings.Contains(b.String(), "answer") {
		t.Fatal(b.String())
	}
}

func TestGuideGrowth(t *testing.T) {
	var b bytes.Buffer
	if err := query([]string{"--catalog", "growth"}, func(string) string { panic("catalog read environment") }, &b); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Schema        string
		GrowthAliases []world.PetGrowthAlias
		Records       []world.PetGrowthFact
	}
	if json.Unmarshal(b.Bytes(), &got) != nil || got.Schema != "stoneage.growth.v1" || len(got.GrowthAliases) != 4 || got.GrowthAliases[0].AlbumName != "霍尔克" || len(got.Records) != 153 || got.Records[0].Pet != "乌力乌力" || strings.Contains(b.String(), "where") {
		t.Fatal("growth catalog")
	}
}

func TestGuideDarkCave(t *testing.T) {
	var out bytes.Buffer
	if err := query([]string{"--catalog", "dark-cave"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Schema  string
		Records []world.DarkCaveFact
	}
	if json.Unmarshal(out.Bytes(), &doc) != nil || doc.Schema != "stoneage.dark-cave.v1" || len(doc.Records) != 2 || doc.Records[1].LandingFloor != 32021 || len(doc.Records[0].Enemies) != 5 {
		t.Fatal(out.String())
	}
	out.Reset()
	if err := query([]string{"--answer", "帖拉所伊朵多少级？"}, func(string) string { return "" }, &out); err != nil || !strings.Contains(out.String(), "最高 120 级") {
		t.Fatal(err, out.String())
	}
}

func TestGuideMarefia(t *testing.T) {
	root := t.TempDir()
	args := []string{"--catalog", "marefia", root}
	var out bytes.Buffer
	if query(args, os.Getenv, &out) == nil || out.Len() != 0 {
		t.Fatal("missing files must not produce a catalog")
	}
	dir := filepath.Join(root, "npc", "pettalk")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"pettalk.menu": "PETTEMPNO:pet.arg,718END\n",
		"pet.arg":      "EVENTRUN27:\nFREE:LV>0\nPET:LV=15\nFLOOR:1400\nLimitLevel:20\nTalkMsg:privateOVER\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := query(args, os.Getenv, &out); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Schema  string
		Records []world.MarefiaFact
	}
	if json.Unmarshal(out.Bytes(), &result) != nil || result.Schema != "stoneage.marefia.v1" || len(result.Records) != 1 || result.Records[0].Floor != 1400 || strings.Contains(out.String(), "private") {
		t.Fatal(out.String())
	}
}

func TestMarefiaAnswer(t *testing.T) {
	root := t.TempDir()
	env := func(k string) string {
		if k == "STONEAGE_GUIDE_DATA" {
			return root
		}
		return ""
	}
	args := []string{"--answer", "一代 MM 15级去哪看风景？"}
	var out bytes.Buffer
	if query(args, env, &out) == nil || out.Len() != 0 {
		t.Fatal("missing configured data")
	}
	dir := filepath.Join(root, "npc", "pettalk")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"pettalk.menu": "PETTEMPNO:pet.arg,718END\n", "pet.arg": "EVENTRUN27:\nFREE:LV>0\nPET:LV=15\nFLOOR:1400\nLimitLevel:20\nTalkMsg:privateOVER\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := query(args, env, &out); err != nil || !strings.Contains(out.String(), "1400") || strings.Contains(out.String(), "private") {
		t.Fatal(err, out.String())
	}
}

func TestGuideMaterialQuestion(t *testing.T) {
	root := os.Getenv("STONEAGE_TEST_DATA")
	if root == "" {
		t.Skip("requires public game data")
	}
	getenv := func(key string) string {
		if key == "STONEAGE_GUIDE_DATA" {
			return root
		}
		return ""
	}
	var out bytes.Buffer
	if err := query([]string{"--answer", "千年花在哪里打？"}, getenv, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "地图 300，坐标 155，229") || !strings.Contains(out.String(), "道具 11899") {
		t.Fatal(out.String())
	}
	out.Reset()
	if err := query([]string{"--answer", "新月果有啥用？"}, getenv, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "宠物蛋四级加血药剂材料") {
		t.Fatal(out.String())
	}
}

func TestGuideRestoredMaterial(t *testing.T) {
	root, ref := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if root == "" || ref == "" {
		t.Skip("requires source and reference packs")
	}
	env := func(k string) string {
		return map[string]string{"STONEAGE_GUIDE_DATA": root, "STONEAGE_GUIDE_REFERENCE": ref}[k]
	}
	var out bytes.Buffer
	if err := query([]string{"--answer", "哪里打麻黄藻"}, env, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "道具 1571") {
		t.Fatal(out.String())
	}
}

func TestGuideMissingMaterialWithoutMM(t *testing.T) {
	root := t.TempDir()
	env := func(k string) string {
		if k == "STONEAGE_GUIDE_DATA" {
			return root
		}
		return ""
	}
	var out bytes.Buffer
	if err := query([]string{"--answer", "不存在的素材在哪里打"}, env, &out); err != nil || !strings.Contains(out.String(), "未命中") {
		t.Fatalf("%v %s", err, out.String())
	}
}

func TestGuideStoneCatalog(t *testing.T) {
	var out bytes.Buffer
	if err := query([]string{"--catalog", "stones"}, os.Getenv, &out); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Schema       string
		Records      []world.MarefiaStoneFact
		SocketAdvice string
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Schema != "stoneage.stones.v1" || len(got.Records) != 4 || got.Records[2].Floor != 30001 || !strings.Contains(got.SocketAdvice, "1/9") {
		t.Fatal(err, got)
	}
}

func TestGuideJourneys(t *testing.T) {
	var b bytes.Buffer
	if err := query([]string{"--catalog", "journeys"}, os.Getenv, &b); err != nil {
		t.Fatal(err)
	}
	var d struct {
		Schema  string
		Records []world.JourneyFact
	}
	if err := json.Unmarshal(b.Bytes(), &d); err != nil || d.Schema != "stoneage.journeys.v1" || len(d.Records) != 6 || !strings.Contains(d.Records[0].Text, "五兄弟") {
		t.Error(err, d)
	}
}
