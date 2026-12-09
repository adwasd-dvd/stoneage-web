package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func exact(name string) (string, bool) {
	known := map[string]string{"鱼鳃草": "鱼鳃草", "行至玛": "行至玛丽娜丝的羽毛"}
	full, ok := known[name]
	return full, ok
}

func TestParseSourceSplitsGluedCommandsAndAliases(t *testing.T) {
	lines := parseSource("\ufeff地图 2000\n延迟1000\n对话框,1\n错误转跳 A\n-----\n；说明\n延时 300\n")
	var got []string
	for _, l := range lines {
		got = append(got, l.cmd+"|"+l.rest)
	}
	want := []string{"地图|2000", "延迟|1000", "对话框|,1", "错误跳转|A", "延迟|300"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTranslateJumpsAndTalks(t *testing.T) {
	src := strings.Join([]string{
		"设定等待 地图,5000",
		"地图 2000",
		"坐标 10 10",
		"人物方向 东",
		"对话 你好 2",
		"对话框 ,1",
		"错误跳转 重来",
		"点击按钮 确定",
		"切换地图 12 10",
		"地图 2001",
		"正确跳转 到了",
		"道具有 ?,鱼鳃草",
		"错误跳转 买草",
		"左按 312 312",
		"左按 440 94",
		"标记 到了",
		"结束",
	}, "\n")
	p := translate(parseSource(src), exact)
	want := [][]string{
		{"waitmap", "2000", "5"},
		{"walkpos", "10", "10"},
		{"w", "0", "0", "东", "required"},
		{"~say", "你好"},
		{"waitdlg", "?", "0", "3", "重来"},
		{"button", "确定"},
		{"chmap", "12", "10"},
		{"waitmap", "2001", "5", "~s2-1"},
		{"goto", "到了"},
		{"label", "~s2-1"},
		{"ifitem", "?", "!=", "鱼鳃草", "买草"},
		{"button", "确定"},
		{"review", "左按", "440 94"},
		{"label", "到了"},
		{"end"},
	}
	if !reflect.DeepEqual(p.steps, want) {
		t.Fatalf("steps:\n%q\nwant:\n%q", p.steps, want)
	}
	if len(p.notes) != 1 || p.notes[0].Kind != "unsupported" {
		t.Fatalf("notes = %+v", p.notes)
	}
}

func TestTranslateEchoBarrierAndPartialItem(t *testing.T) {
	p := translate(parseSource("对话 `\n听见 `\n使用道具 行至玛\n设定 自动逃跑|穿墙走路\n取消 原地锁定"), exact)
	want := [][]string{{"~say", "`"}, {"useitem", "行至玛丽娜丝的羽毛"}, {"set", "自动逃跑", "1"}, {"set", "原地保护", "0"}}
	if !reflect.DeepEqual(p.steps, want) {
		t.Fatalf("steps = %q", p.steps)
	}
	if len(p.fixes) != 1 || len(p.notes) != 0 {
		t.Fatalf("fixes = %+v notes = %+v", p.fixes, p.notes)
	}
}

// testWorld is a 20x20 floor 2000 with a wall at x=5 and a warp at (12,10) to
// floor 2001, plus an exchange NPC at (11,10) answering the keyword 开门.
func testWorld() *world {
	floor := func(id int) *data.Floor { return &data.Floor{ID: id, W: 20, H: 20} }
	w := &world{
		floors:   map[int]*data.Floor{2000: floor(2000), 2001: floor(2001)},
		walkable: func(f *data.Floor, x, y int) bool { return f.In(x, y) && x != 5 },
		warps: map[int]map[[2]int]data.Warp{2000: {{12, 10}: {Floor: 2000, X: 12, Y: 10, ToFloor: 2001, ToX: 1, ToY: 1}},
			2001: {}},
		npcs: map[int][]data.NPC{2000: {{Floor: 2000, X: 11, Y: 10, X1: 11, Y1: 10, X2: 11, Y2: 10, Name: "门卫",
			Function: "ExChangeMan", Arg: "KeyWord:开门|", Text: "这里已变"}}},
	}
	w.keywords = map[int]map[[2]int]map[string]bool{2000: {{11, 10}: {"开门": true}}}
	return w
}

func TestValidateRepairsAndResolvesKeywords(t *testing.T) {
	src := "地图 2000\n坐标 5 9\n坐标 10 10\n人物方向 东\n对话 开门\n对话框 这里已变\n切换地图 13 10\n地图 2001\n坐标 3 3"
	p := translate(parseSource(src), exact)
	r := testWorld().validate(p)
	if r.status() != "fixable" || len(r.Errors) != 0 || len(r.Warnings) != 0 {
		t.Fatalf("status %s errors %+v warnings %+v", r.status(), r.Errors, r.Warnings)
	}
	want := [][]string{{"waitmap", "2000", "3"}, {"walkpos", "4", "9"}, {"walkpos", "10", "10"}, nil,
		{"npc_keyword", "开门"}, {"waitdlg", "这里已变", "0", "3"}, {"chmap", "12", "10"}, {"waitmap", "2001", "3"}, {"walkpos", "3", "3"}}
	if !reflect.DeepEqual(p.steps, want) {
		t.Fatalf("steps = %q", p.steps)
	}
	if r.Keywords != 1 || r.Warps != 1 || r.BadWarps != 0 || len(r.Repairs) != 2 {
		t.Fatalf("report = %+v", r)
	}
}

func TestValidateReportsBrokenRoutes(t *testing.T) {
	src := "地图 2000\n坐标 25 3\n坐标 1 1\n人物方向 北\n对话 你好\n对话框 ,1\n切换地图 3 3\n地图 2001\n地图 9999"
	r := testWorld().validate(translate(parseSource(src), exact))
	if r.status() != "broken" || r.BadCoords != 1 || r.TalkNoNPC != 1 || r.BadWarps != 1 || !reflect.DeepEqual(r.MissingMaps, []int{9999}) {
		t.Fatalf("report = %+v", r)
	}
}

func TestValidateDropsDecorativeFacing(t *testing.T) {
	p := translate(parseSource("地图 2000\n坐标 1 1\n人物方向 西南\n对话 感谢使用 2\n坐标 2 2"), exact)
	r := testWorld().validate(p)
	if r.status() != "ok" || r.Talks != 0 || p.steps[2] != nil || p.steps[3] != nil {
		t.Fatalf("status %s steps %q", r.status(), p.steps)
	}
}

func TestValidateConfirmsSteppedWarp(t *testing.T) {
	p := translate(parseSource("地图 2000\n坐标 12 10\n坐标 2 2"), exact)
	r := testWorld().validate(p)
	if r.status() != "fixable" || !reflect.DeepEqual(r.Floors, []int{2000, 2001}) {
		t.Fatalf("status %s report %+v", r.status(), r)
	}
	if !reflect.DeepEqual(p.steps[2], []string{"waitmap", "2001"}) {
		t.Fatalf("steps = %q", p.steps)
	}
}

func TestLibraryLoadsAsNativeScripts(t *testing.T) {
	p := translate(parseSource("地图 2000\n坐标 10 10\n设定 自动逃跑\n人物方向 东\n对话 开门\n切换地图 12 10\n地图 2001\n坐标 3 3\n结束"), exact)
	e := &entry{ID: "s2-test", Rel: "a/b.txt", Title: "测试", Category: "交通", Program: p, Report: testWorld().validate(p)}
	if !pilotReady(e) {
		t.Fatalf("not ready: %s %+v", e.status(), e.Report)
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "lib.json")
	if err := writeLibrary(out, "../../internal/activities/script_commands.json", []*entry{e}); err != nil {
		t.Fatal(err)
	}
	programs, err := activities.LoadScripts(out)
	if err != nil {
		t.Fatal(err)
	}
	got := programs[0]
	want := [][]string{{"waitmap", "2000", "3"}, {"walkpos", "10", "10"}, {"set", "自动逃跑", "1"}, {"npc_keyword", "开门"},
		{"chmap", "12", "10"}, {"waitmap", "2001", "3"}, {"walkpos", "3", "3"}, {"end"}}
	if got.ID != "s2-test" || got.Floor != 2000 || got.Anchor != (activities.Point{10, 10}) || !reflect.DeepEqual(got.Code, want) {
		t.Fatalf("program = %+v", got)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatal(err)
	}
}

func TestParseSourceSplitsOnAnyWhitespaceAndKeepsUnknownLines(t *testing.T) {
	src := "地图 100\n坐标\t3\t4\n切换地图　5 6\n未知动作 42\n=====\n；注释\n// 注释\n=====风城=====\n结束"
	lines := parseSource(src)
	var got []string
	for _, l := range lines {
		got = append(got, l.cmd+"|"+l.rest)
	}
	want := []string{"地图|100", "坐标|3\t4", "切换地图|5 6", unknownCommand + "|未知动作 42", "结束|"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	p := translate(lines, exact)
	steps := [][]string{{"waitmap", "100"}, {"walkpos", "3", "4"}, {"chmap", "5", "6"}, {"review", unknownCommand, "未知动作 42"}, {"end"}}
	if !reflect.DeepEqual(p.steps[0][:2], steps[0]) || !reflect.DeepEqual(p.steps[1:], steps[1:]) {
		t.Fatalf("steps = %q", p.steps)
	}
	if len(p.notes) != 1 || p.notes[0].Line != 4 || p.notes[0].Kind != "unsupported" {
		t.Fatalf("notes = %+v", p.notes)
	}
}

func TestUnknownLineBlocksPilot(t *testing.T) {
	p := translate(parseSource("地图 2000\n坐标 10 10\n脚本说明 这里是一段说明\n坐标 2 2"), exact)
	e := &entry{ID: "s2-x", Rel: "x.txt", Title: "x", Category: "交通", Program: p, Report: testWorld().validate(p)}
	if e.status() != "unsupported" || e.Report.Unsupported[unknownCommand] != 1 || pilotReady(e) {
		t.Fatalf("status %s unsupported %v ready %v", e.status(), e.Report.Unsupported, pilotReady(e))
	}
}
