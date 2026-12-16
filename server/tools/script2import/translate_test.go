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

func exact(name string) (string, int) {
	known := map[string]string{"鱼鳃草": "鱼鳃草", "行至玛": "行至玛丽娜丝的羽毛", "不可思议的贝壳": "不可思议的贝壳"}
	if full, ok := known[name]; ok {
		return full, 1
	}
	if name == "羽毛" {
		return "", 3
	}
	return "", 0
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
		{"button", "左键"},
		{"chmap", "12", "10"},
		{"waitmap", "2001", "5", "~s2-1"},
		{"goto", "到了"},
		{"label", "~s2-1"},
		{"ifitem", "?", "!=", "鱼鳃草", "买草"},
		{"button", "左键"},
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
	replay := map[string]replayResult{"s2-test": {ID: "s2-test", Passed: true, Minutes: 1.2, Floor: 2001, At: [2]int{3, 3}, GoldDelta: -300}}
	if err := writeLibrary(out, "../../internal/activities/script_commands.json", []*entry{e}, &data.Game{}, replay); err != nil {
		t.Fatal(err)
	}
	programs, err := activities.LoadScripts(out)
	if err != nil {
		t.Fatal(err)
	}
	got := programs[0]
	if c := got.Contract; c == nil || c.Status != activities.ContractPending || *c.Requires.At != (activities.ContractPlace{Floor: 2000, Anchor: activities.Point{10, 10}}) ||
		*c.Produces.At != (activities.ContractPlace{Floor: 2001, Anchor: activities.Point{3, 3}}) || c.Consumes.Minutes != 2 || c.Consumes.Gold != 300 {
		t.Fatalf("contract = %+v", got.Contract)
	}
	// Walk, keyword talk, walk: the program becomes a composite of three
	// segments, each runnable on its own from where the previous one ended.
	segments := []string{"s2-test-1", "s2-test-2", "s2-test-3"}
	if got.ID != "s2-test" || got.Floor != 2000 || got.Anchor != (activities.Point{10, 10}) || !reflect.DeepEqual(got.Segments, segments) ||
		!reflect.DeepEqual(got.Code, [][]string{{"run", "s2-test-1"}, {"run", "s2-test-2"}, {"run", "s2-test-3"}}) || len(programs) != 4 {
		t.Fatalf("program = %+v", got)
	}
	want := [][][]string{
		{{"waitmap", "2000", "3"}, {"walkpos", "10", "10"}, {"set", "自动逃跑", "1"}, {"end"}},
		{{"set", "自动逃跑", "1"}, {"waitmap", "2000", "3"}, {"walkpos", "10", "10"}, {"npc_keyword", "开门"}, {"end"}},
		{{"set", "自动逃跑", "1"}, {"waitmap", "2000", "3"}, {"chmap", "12", "10"}, {"waitmap", "2001", "3"}, {"walkpos", "3", "3"}, {"end"}},
	}
	for i, seg := range programs[1:] {
		if seg.ID != segments[i] || seg.Category != activities.SegmentCategory || !reflect.DeepEqual(seg.Code, want[i]) ||
			seg.Contract == nil || seg.Contract.Status != activities.ContractPending || seg.Contract.Requires.At.Floor != 2000 {
			t.Errorf("segment %d = %+v code %q", i, seg, seg.Code)
		}
	}
	if last := programs[3].Contract; last.Produces.At.Floor != 2001 || last.Consumes.Gold != 300 {
		t.Errorf("last segment contract = %+v", last)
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

func TestTranslateWindowClicksTwoStepsPetMailAndItemScopes(t *testing.T) {
	src := strings.Join([]string{
		"人物方向 东",
		"对话 让开",
		"左按 237 311",
		"对话框 选择,1",
		"左按 305 157",
		"坐标 10 10",
		"二步 10 10 西南",
		"宠物邮件 0,不可思议的贝壳,2",
		"道具有 *,羽毛",
		"正确跳转 有",
		"道具有 104-105,鱼鳃草",
		"错误跳转 没有",
		"道具有 启动石",
		"左按 416 168",
	}, "\n")
	p := translate(parseSource(src), exact)
	want := [][]string{
		{"w", "0", "0", "东", "required"},
		{"~say", "让开"},
		{"button", "左键"},
		{"waitdlg", "选择", "1", "3"},
		{"review", "左按", "305 157"},
		{"walkpos", "10", "10"},
		{"walkpos", "10", "10"},
		{"walkpos", "8", "12"},
		{"petmail", "0", "不可思议的贝壳", "2"},
		{"ifitem", "*", "LIKE", "*羽毛*", "有"},
		{"ifitem", "104-105", "!=", "鱼鳃草", "没有"},
		{"~click", "416", "168"},
	}
	if !reflect.DeepEqual(p.steps, want) {
		t.Fatalf("steps:\n%q\nwant:\n%q", p.steps, want)
	}
	var unsupported []string
	for _, n := range p.notes {
		if n.Kind == "unsupported" {
			unsupported = append(unsupported, n.Detail)
		}
	}
	if len(unsupported) != 2 || !strings.HasPrefix(unsupported[0], "左按") || !strings.HasPrefix(unsupported[1], "道具有") {
		t.Fatalf("unsupported = %q", unsupported)
	}
}

func TestScreenTileMatchesClientProjection(t *testing.T) {
	for _, test := range []struct{ sx, sy, dx, dy int }{
		{320, 240, 0, 0}, {352, 216, 1, 0}, {352, 264, 0, 1}, {320, 192, 1, -1},
		{485, 369, 0, 5}, {484, 158, 4, 1}, {316, 138, 2, -2}, {194, 140, 0, -4},
	} {
		if dx, dy := screenTile(test.sx, test.sy); dx != test.dx || dy != test.dy {
			t.Errorf("(%d,%d) → (%d,%d), want (%d,%d)", test.sx, test.sy, dx, dy, test.dx, test.dy)
		}
	}
}

func TestValidateResolvesMapClicks(t *testing.T) {
	// From (10,10) a click three tiles east crosses the warp at (12,10).
	src := "地图 2000\n坐标 10 10\n左按 416 168\n地图 2001\n坐标 3 3\n左按 384 240\n左按 384 240"
	p := translate(parseSource(src), exact)
	r := testWorld().validate(p)
	want := [][]string{{"waitmap", "2000", "3"}, {"walkpos", "10", "10"}, {"chmap", "12", "10"}, {"waitmap", "2001", "3"},
		{"walkpos", "3", "3"}, {"walkpos", "4", "4"}, {"review", "左按", "384 240"}}
	if !reflect.DeepEqual(p.steps, want) {
		t.Fatalf("steps = %q", p.steps)
	}
	if r.Unsupported["左按"] != 1 || r.Warps != 1 || len(r.Repairs) != 2 || len(r.Errors) != 0 {
		t.Fatalf("report = %+v", r)
	}
}

func TestFeatherByDestination(t *testing.T) {
	feathers := map[int]string{5000: "福尔德村|福尔德村", 5106: "长老房间|达那村", 3400: "奇喀喀村|奇喀喀村", 3300: "乌鲁力村|乌鲁力村"}
	for name, want := range map[string]string{"飞行至福尔": "feather:5000", "至福": "feather:5000", "行至达那": "feather:5106",
		"飞行至达": "feather:5106", "行至奇": "feather:3400", "福尔德村": "feather:5000", "村": "", "至伊甸": ""} {
		got, n := featherByDestination(feathers, name)
		if got != want || (n == 1) != (want != "") {
			t.Errorf("%s → %q (%d), want %q", name, got, n, want)
		}
	}
}

func TestValidateTalksToGatekeeperOnWarp(t *testing.T) {
	w := testWorld()
	w.warps[2000][[2]int{15, 10}] = data.Warp{Floor: 2000, X: 15, Y: 10, ToFloor: 2001, ToX: 2, ToY: 2}
	w.npcs[2000] = append(w.npcs[2000], data.NPC{Floor: 2000, X: 15, Y: 10, Name: "守门人", Function: "WarpMan",
		Arg: "WARP:2001,2,2|FREE:LV>64&ENDEV=4|MONEY:-1"})
	p := translate(parseSource("地图 2000\n坐标 14 10\n切换地图 15 10\n坐标 3 3"), exact)
	r := w.validate(p)
	want := [][]string{{"waitmap", "2000", "3"}, {"walkpos", "14", "10"}, {"talk", "15", "10"}, {"button", "左键"},
		{"waitmap", "2001"}, {"walkpos", "3", "3"}}
	if !reflect.DeepEqual(p.steps, want) || len(r.Errors) != 0 {
		t.Fatalf("steps = %q errors %+v", p.steps, r.Errors)
	}
	if !reflect.DeepEqual(r.Gates, []string{"守门人：LV>64&ENDEV=4"}) || !reflect.DeepEqual(r.Floors, []int{2000, 2001}) {
		t.Fatalf("gates %q floors %v", r.Gates, r.Floors)
	}
	// From two tiles away the route first steps next to the gatekeeper.
	p = translate(parseSource("地图 2000\n坐标 13 10\n切换地图 15 10\n地图 2001"), exact)
	r = w.validate(p)
	want = [][]string{{"waitmap", "2000", "3"}, {"walkpos", "13", "10"}, {"walkpos", "14", "10"}, {"talk", "15", "10"},
		{"button", "左键"}, {"waitmap", "2001", "3"}}
	if !reflect.DeepEqual(p.steps, want) || len(r.Errors) != 0 {
		t.Fatalf("steps = %q errors %+v", p.steps, r.Errors)
	}
}

// The pet of 宠物邮件 must be 0 (any idle pet) or a pet slot 1..5; anything
// else goes to review instead of becoming a runnable petmail step (#554).
func TestTranslatePetMailRejectsInvalidPet(t *testing.T) {
	for _, pet := range []string{"-1", "6", "x", ""} {
		p := translate(parseSource("宠物邮件 "+pet+",,1"), exact)
		if len(p.steps) != 1 || p.steps[0][0] != "review" {
			t.Errorf("宠物邮件 %q,,1 -> %q, want review", pet, p.steps)
		}
	}
	for _, pet := range []string{"0", "1", "5"} {
		p := translate(parseSource("宠物邮件 "+pet+",,1"), exact)
		if want := [][]string{{"petmail", pet, "", "1"}}; !reflect.DeepEqual(p.steps, want) {
			t.Errorf("宠物邮件 %q,,1 -> %q, want %q", pet, p.steps, want)
		}
	}
}

func TestImplicitTalkAfterWalk(t *testing.T) {
	for _, tc := range []struct {
		name, tail string
		want       bool
	}{
		{"ask", "对话 你好\n对话框 这里已变", true},
		{"delayed", "延迟 1000\n对话 你好\n延迟 1000\n左按 311 311", true},
		{"chat", "对话 你好", false},
		{"different dialog", "对话 你好\n对话框 天气", false},
		{"explicit", "人物方向 东\n对话 你好\n对话框 ", false},
		{"multiple", "对话 你好\n点击按钮 确定", false},
		{"uncertain", "标记 循环\n坐标 10 10\n对话 你好\n点击按钮 确定", false},
		{"keyword only", "对话 你好\n点击按钮 确定", false},
		{"map mismatch", "对话 你好\n点击按钮 确定\n地图 2000", false},
		{"wait map mismatch", "对话 你好\n对话框 这里已变\n延迟 1000\n点击按钮 确定\n地图 2000", false},
		{"paid", "对话 招募队友\n点击按钮 确定", true},
		{"gate", "对话 你好\n点击按钮 确定\n地图 2001", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := testWorld()
			if tc.name != "keyword only" {
				w.keywords = nil
				w.npcs[2000][0].Arg = ""
			}
			switch tc.name {
			case "multiple":
				w.npcs[2000] = append(w.npcs[2000], data.NPC{X: 10, Y: 11, Function: "ExChangeMan"})
			case "paid", "gate", "map mismatch", "wait map mismatch":
				w.npcs[2000][0].Function = "WarpMan"
				w.npcs[2000][0].Arg = "WARP:2001,3,4|FREE:ITEM=99|FreeMsg:通行|PayMsg:收费|MONEY:500|"
			}
			p := translate(parseSource("地图 2000\n坐标 10 10\n"+tc.tail), exact)
			r := w.validate(p)
			found := false
			for _, s := range p.steps {
				if reflect.DeepEqual(s, []string{"talk", "11", "10"}) {
					found = true
				}
			}
			if found || (len(r.TalkHints) > 0) != tc.want || len(r.Gates) != 0 {
				t.Fatalf("steps %q report %+v", p.steps, r)
			}
		})
	}
}
