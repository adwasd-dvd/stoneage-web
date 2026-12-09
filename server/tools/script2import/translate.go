package main

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// A source line of the second community pack. Commands are Chinese words,
// for example `地图 7407`, `坐标 22 8` and `对话框 ,1`.
type sourceLine struct {
	n    int
	cmd  string
	rest string
}

// aliases maps spelling variants found in the pack to one command name.
var aliases = map[string]string{
	"延时": "延迟", "错误转跳": "错误跳转", "误跳转": "错误跳转", "设置": "设定", "end": "结束", "说话": "对话",
	"鼠标": "鼠移", "听说": "听见",
}

// commands lists every command of the pack. The value tells how the
// translator treats it. Commands without a native equivalent are kept in the
// report so they can be reviewed instead of silently dropped.
var commands = map[string]string{
	"地图": "wait", "坐标": "walk", "切换地图": "warp", "延迟": "delay", "标记": "label", "跳转": "goto",
	"正确跳转": "jump", "错误跳转": "jump", "正确调用": "jump", "错误调用": "jump", "调用": "call", "返回": "return",
	"结束": "end", "暂停": "pause", "人物方向": "face", "对话": "say", "对话框": "wait", "点击按钮": "button",
	"设定等待": "timeout", "设定": "setting", "取消": "setting", "锁定": "lock", "清屏": "client", "信息": "client",
	"小爱在线": "client", unknownCommand: "unsupported", "开始位置": "start", "任意位置": "start", "听见": "wait",
	"道具有": "check", "宠物有": "check", "道具数": "check", "宠物数": "check", "道具空": "check", "人物状态": "check",
	"游戏状态": "check", "宠物状态": "check", "队员数": "check",
	"使用道具": "useitem", "购买": "buy", "购买道具": "buy", "登出": "logout", "战宠": "pet",
	"左按": "click", "二步": "twostep", "宠物邮件": "petmail",
	// No verified native equivalent yet.
	"右按": "unsupported", "鼠移": "unsupported", "双击": "unsupported", "点": "unsupported",
	"银行": "unsupported", "丢弃道具": "unsupported", "动作": "unsupported", "移动道具": "unsupported",
	"料理": "unsupported", "合成": "unsupported", "加入队伍": "unsupported", "脱离队伍": "unsupported",
	"领取道具": "unsupported", "寄放道具": "unsupported", "寄放宠物": "unsupported", "领取宠物": "unsupported",
	"宠物动作": "unsupported", "人物动作": "unsupported", "捡身边的道具": "unsupported",
	"瞬移": "unsupported", "战斗": "unsupported", "出售道具": "unsupported", "出售": "unsupported",
	"丢弃宠物": "unsupported", "卖宠": "unsupported",
}

var commandsByLength = func() []string {
	names := make([]string, 0, len(commands)+len(aliases))
	for name := range commands {
		names = append(names, name)
	}
	for name := range aliases {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		return len(names[i]) > len(names[j]) || len(names[i]) == len(names[j]) && names[i] < names[j]
	})
	return names
}()

// unknownCommand marks a line that is neither a command nor an explicit
// comment or decoration. It is reported for review and blocks the pilot.
const unknownCommand = "未识别行"

// ignorable reports explicit comments (；, ;, //, ', #), section banners
// that open with a rule (`=====风城=====`, `-----//说明`, `〓〓〓`) and
// decoration lines made only of punctuation or symbols.
func ignorable(line string) bool {
	for _, prefix := range []string{"；", ";", "//", "'", "#", "===", "---", "〓", "\\\\"} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return strings.IndexFunc(line, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) < 0
}

func parseSource(text string) []sourceLine {
	text = strings.TrimPrefix(text, "\ufeff")
	var out []sourceLine
	for i, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || ignorable(line) {
			continue
		}
		cmd, rest := line, ""
		if at := strings.IndexFunc(line, unicode.IsSpace); at >= 0 {
			cmd, rest = line[:at], line[at:]
		}
		if c, ok := aliases[cmd]; ok {
			cmd = c
		}
		if _, ok := commands[cmd]; !ok {
			// Some lines glue the argument to the command, e.g. `延迟1000` or `对话框,1`.
			cmd = ""
			for _, name := range commandsByLength {
				if tail, ok := strings.CutPrefix(line, name); ok && tail != "" && strings.ContainsAny(tail[:1], "0123456789,，") {
					cmd, rest = name, tail
					if c, ok := aliases[cmd]; ok {
						cmd = c
					}
					break
				}
			}
			if cmd == "" {
				cmd, rest = unknownCommand, line
			}
		}
		out = append(out, sourceLine{n: i + 1, cmd: cmd, rest: strings.TrimSpace(rest)})
	}
	return out
}

func splitArgs(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(strings.ReplaceAll(s, "，", ","), ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func point(s string) (int, int, bool) {
	f := strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == ',' || r == '，' })
	if len(f) < 2 {
		return 0, 0, false
	}
	x, ex := strconv.Atoi(f[0])
	y, ey := strconv.Atoi(f[1])
	return x, y, ex == nil && ey == nil && x >= 0 && y >= 0
}

var directions = map[string][2]int{"北": {0, -1}, "东北": {1, -1}, "东": {1, 0}, "东南": {1, 1},
	"南": {0, 1}, "西南": {-1, 1}, "西": {-1, 0}, "西北": {-1, -1}}

// settings maps the pack's helper switches to the setting names the native
// script runtime understands. An empty value means a client preference the
// server already owns and the step is omitted.
var settings = map[string]string{
	"自动逃跑": "自动逃跑", "快速遇敌": "快速遇敌", "原地锁定": "原地保护", "锁定原地": "原地保护", "原地遇敌": "原地遇敌",
	"走路遇敌": "走动遇敌", "自动捕宠": "自动捉宠", "自动捉宠": "自动捉宠", "自动捕捉": "自动捉宠", "快速捕宠": "自动捉宠",
	"快速战斗": "快速战斗", "自动战斗": "自动战斗", "快速走路": "快速行走", "掉线重登": "断线重登", "自动叠加": "自动堆叠",
	"自动挑战": "自动KNPC", "关闭特效": "",
	"穿墙走路": "", "穿墙行走": "", "显示经验": "", "落马逃跑": "", "锁定宠物": "", "指定攻击": "",
}

var comparators = map[string]string{"==": "=", "=": "=", "!=": "!=", "<>": "!=", "<": "<", "<=": "<=", ">": ">", ">=": ">="}
var negated = map[string]string{"=": "!=", "!=": "=", "<": ">=", "<=": ">", ">": "<=", ">=": "<"}

// condition is a translated check. positive builds a step that jumps to
// target when the source condition holds; negative does the same when it
// does not hold. A nil negative is emitted through a skip label.
type condition struct {
	positive func(target string) []string
	negative func(target string) []string
	line     int
	bare     []string // emitted when no jump follows
	used     bool
}

type waitStep struct {
	step    []string // without timeout and branch
	kind    string   // 地图, 对话框
	line    int
	onOK    string
	onFail  string
	okCall  bool
	errCall bool
}

// Finding is one validation or translation note for a script.
type finding struct {
	Line   int
	Kind   string
	Detail string
}

type program struct {
	steps   [][]string
	lines   []int
	notes   []finding
	start   *startPoint
	anyway  bool // 任意位置
	fixes   []finding
	dropped map[string]int
}

type startPoint struct{ floor, x, y int }

// itemResolver turns a partial item name used by the pack into the server's
// full item name. matches counts the server items whose name contains it;
// full is set only when exactly one does or the name is exact.
type itemResolver func(name string) (full string, matches int)

type translator struct {
	p        *program
	timeouts map[string]int
	pending  *waitStep
	cond     *condition
	face     string
	faceLine int
	lastSay  string
	dialog   bool // the last action opened or answered an NPC window
	capture  bool
	items    itemResolver
	labels   int
}

func (t *translator) emit(line int, step ...string) {
	t.p.steps = append(t.p.steps, step)
	t.p.lines = append(t.p.lines, line)
	switch step[0] {
	case "waitdlg", "button", "w", "~say":
		t.dialog = true
	case "walkpos", "chmap", "waitmap", "~click":
		t.dialog = false
	}
}

func (t *translator) note(line int, kind, detail string) {
	t.p.notes = append(t.p.notes, finding{line, kind, detail})
}

func (t *translator) fix(line int, detail string) {
	t.p.fixes = append(t.p.fixes, finding{line, "repair", detail})
}

func (t *translator) label() string {
	t.labels++
	return fmt.Sprintf("~s2-%d", t.labels)
}

func (t *translator) timeout(kind string) string {
	if s := t.timeouts[kind]; s > 0 {
		return strconv.Itoa(min(s, 15))
	}
	return "3"
}

// flushWait emits a pending wait together with the jumps that followed it.
func (t *translator) flushWait() {
	w := t.pending
	if w == nil {
		return
	}
	t.pending = nil
	wait := append(append([]string{}, w.step...), t.timeout(w.kind))
	jump := func(target string, call bool) {
		if call {
			t.emit(w.line, "call", target)
		} else {
			t.emit(w.line, "goto", target)
		}
	}
	switch {
	case w.onOK == "" && w.onFail == "":
		t.emit(w.line, wait...)
	case w.onOK == "" && !w.errCall:
		t.emit(w.line, append(wait, w.onFail)...)
	case w.onOK == "":
		skip, done := t.label(), t.label()
		t.emit(w.line, append(wait, skip)...)
		t.emit(w.line, "goto", done)
		t.emit(w.line, "label", skip)
		jump(w.onFail, true)
		t.emit(w.line, "label", done)
	case w.onFail == "":
		skip := t.label()
		t.emit(w.line, append(wait, skip)...)
		jump(w.onOK, w.okCall)
		t.emit(w.line, "label", skip)
	default:
		fail, done := t.label(), t.label()
		t.emit(w.line, append(wait, fail)...)
		jump(w.onOK, w.okCall)
		t.emit(w.line, "goto", done)
		t.emit(w.line, "label", fail)
		jump(w.onFail, w.errCall)
		t.emit(w.line, "label", done)
	}
}

func (t *translator) flushCond() {
	if c := t.cond; c != nil && !c.used && c.bare != nil {
		t.emit(c.line, c.bare...)
	}
	t.cond = nil
}

func (t *translator) jumpTo(line sourceLine) {
	target := strings.TrimSpace(line.rest)
	if target == "" {
		t.note(line.n, "warn", "跳转缺少目标，已忽略")
		return
	}
	ok := strings.HasPrefix(line.cmd, "正确")
	call := strings.HasSuffix(line.cmd, "调用")
	if w := t.pending; w != nil {
		if ok {
			w.onOK, w.okCall = target, call
		} else {
			w.onFail, w.errCall = target, call
		}
		return
	}
	if c := t.cond; c != nil {
		c.used = true
		if call {
			target = "call " + target
		}
		if ok {
			t.emit(line.n, c.positive(target)...)
		} else if c.negative != nil {
			t.emit(line.n, c.negative(target)...)
		} else {
			skip := t.label()
			t.emit(line.n, c.positive(skip)...)
			if call {
				t.emit(line.n, "call", strings.TrimPrefix(target, "call "))
			} else {
				t.emit(line.n, "goto", target)
			}
			t.emit(line.n, "label", skip)
		}
		return
	}
	t.note(line.n, "unsupported", line.cmd+" 前面没有可判断的条件（旧助手按上一动作成败跳转）")
}

func translate(lines []sourceLine, items itemResolver) *program {
	t := &translator{p: &program{dropped: map[string]int{}}, timeouts: map[string]int{}, items: items}
	for _, l := range lines {
		if l.cmd == "设定" || l.cmd == "取消" {
			for _, s := range strings.FieldsFunc(l.rest, func(r rune) bool { return r == '|' || r == ',' }) {
				if settings[strings.TrimSpace(s)] == "自动捉宠" && l.cmd == "设定" {
					t.capture = true
				}
			}
		}
	}
	for i, l := range lines {
		kind := commands[l.cmd]
		switch kind {
		case "jump":
			t.jumpTo(l)
			continue
		case "delay", "client", "timeout":
		default:
			t.flushWait()
			t.flushCond()
		}
		if kind != "say" && kind != "delay" && kind != "client" && kind != "wait" && kind != "button" && kind != "timeout" {
			t.face = ""
		}
		switch kind {
		case "walk", "warp":
			x, y, ok := point(l.rest)
			if !ok {
				t.note(l.n, "error", l.cmd+" 坐标无法解析："+l.rest)
				continue
			}
			op := "walkpos"
			if kind == "warp" {
				op = "chmap"
			}
			t.emit(l.n, op, strconv.Itoa(x), strconv.Itoa(y))
		case "delay":
			ms, err := strconv.Atoi(strings.Trim(l.rest, ", "))
			if err != nil || ms < 0 {
				t.note(l.n, "warn", "延迟无法解析，已忽略")
				continue
			}
			t.emit(l.n, "delay", strconv.Itoa(min(ms, 120000)))
		case "label":
			if l.rest == "" {
				continue
			}
			t.emit(l.n, "label", l.rest)
		case "goto":
			t.emit(l.n, "goto", l.rest)
		case "call":
			t.emit(l.n, "call", l.rest)
		case "return":
			t.emit(l.n, "return")
		case "end":
			t.emit(l.n, "end")
		case "pause":
			t.emit(l.n, "pause")
			t.note(l.n, "runtime", "暂停在居民运行中会结束脚本，需确认是否应作为终点")
		case "client":
			t.p.dropped[l.cmd]++
		case "timeout":
			for _, part := range strings.Split(l.rest, "|") {
				a := splitArgs(part)
				if len(a) == 2 {
					if ms, err := strconv.Atoi(a[1]); err == nil {
						t.timeouts[a[0]] = (ms + 999) / 1000
					}
				}
			}
		case "start":
			if l.cmd == "任意位置" {
				t.p.anyway = true
				continue
			}
			spec, _, _ := strings.Cut(l.rest, "|")
			floor, at, _ := strings.Cut(spec, ":")
			f, err := strconv.Atoi(floor)
			x, y, ok := point(at)
			if err == nil && ok {
				t.p.start = &startPoint{f, x, y}
			}
		case "face":
			dir := strings.TrimSpace(l.rest)
			if _, ok := directions[dir]; !ok {
				t.note(l.n, "warn", "人物方向无法识别："+dir)
				continue
			}
			t.face, t.faceLine = dir, l.n
			// Only a following chat line or dialog wait turns facing into a talk.
			if next := nextAction(lines, i); next == "对话" || next == "对话框" {
				// A talk is required when the script then waits for or answers a dialog
				// before moving on; otherwise facing and chatting may be decoration.
				need := "optional"
				for _, later := range lines[i+1:] {
					if c := commands[later.cmd]; c == "walk" || c == "warp" || later.cmd == "地图" || c == "face" || c == "label" || c == "goto" {
						break
					}
					if later.cmd == "对话框" || later.cmd == "点击按钮" || later.cmd == "左按" {
						need = "required"
						break
					}
				}
				t.emit(l.n, "w", "0", "0", dir, need)
			} else {
				t.p.dropped["人物方向（仅转向）"]++
			}
		case "say":
			text := sayText(l.rest)
			t.lastSay = text
			t.emit(l.n, "~say", text) // resolved against NPC keywords during validation
		case "wait":
			t.wait(l, lines, i)
		case "button":
			label := strings.TrimSpace(l.rest)
			switch strings.ToUpper(label) {
			case "确定", "OK":
				// The helper's confirm is the left button: OK, or YES on a
				// yes/no window such as a warp gate's.
				t.emit(l.n, "button", "左键")
			case "取消", "CANCEL":
				t.emit(l.n, "button", "右键")
			case "下一页":
				t.emit(l.n, "button", "下一页")
			default:
				t.note(l.n, "unsupported", "点击按钮「"+label+"」没有原生按钮对应")
				t.emit(l.n, "review", "点击按钮", label)
			}
		case "setting":
			for _, s := range strings.FieldsFunc(l.rest, func(r rune) bool { return r == '|' || r == ',' }) {
				s = strings.TrimSpace(s)
				name, known := settings[s]
				switch {
				case s == "":
				case !known:
					t.note(l.n, "warn", "辅助设置「"+s+"」没有原生对应，已略过")
				case name == "":
					t.p.dropped["客户端设置"]++
				default:
					value := "1"
					if l.cmd == "取消" {
						value = "0"
					}
					t.emit(l.n, "set", name, value)
				}
			}
		case "lock":
			names := strings.TrimSpace(l.rest)
			if t.capture && names != "" {
				t.emit(l.n, "set", "捉宠名称", names)
			} else {
				t.p.dropped["锁定攻击目标"]++
			}
		case "check":
			t.check(l)
		case "useitem":
			name := strings.TrimSpace(l.rest)
			if full, n := t.items(name); n == 1 {
				if full != name {
					t.fix(l.n, completed(name, full))
				}
				t.emit(l.n, "useitem", full)
			} else {
				t.note(l.n, "unsupported", "使用道具「"+name+"」在本服道具表中不唯一或不存在")
				t.emit(l.n, "review", "使用道具", name)
			}
		case "buy":
			for _, part := range strings.Split(l.rest, ";") {
				a := splitArgs(part)
				if len(a) == 1 {
					a = append(a, "1")
				}
				if len(a) < 2 {
					t.note(l.n, "warn", "购买参数无法解析")
					continue
				}
				t.emit(l.n, "buy", a[0], a[1])
				t.note(l.n, "runtime", "购买需在本服商店柜台实测")
			}
		case "logout":
			a := splitArgs(l.rest)
			mode := "1"
			if len(a) > 0 && a[0] == "原地" {
				mode = "0"
			}
			t.emit(l.n, "log", mode)
		case "pet":
			n := strings.TrimSpace(l.rest)
			if _, err := strconv.Atoi(n); err != nil {
				t.note(l.n, "warn", "战宠参数无法解析")
				continue
			}
			t.emit(l.n, "chpet", n)
		case "click":
			t.click(l)
		case "twostep":
			t.twoStep(l)
		case "petmail":
			t.petMail(l)
		case "unsupported":
			t.note(l.n, "unsupported", l.cmd+" "+l.rest)
			t.emit(l.n, "review", l.cmd, l.rest)
		}
	}
	t.flushWait()
	t.flushCond()
	return t.p
}

// click translates a left click at a screen point of the 640x480 client.
// Inside an NPC window the point names a button; on the map it is a move
// toward a tile, resolved by the validator against the known position.
func (t *translator) click(l sourceLine) {
	x, y, ok := point(l.rest)
	switch {
	case !ok:
		t.note(l.n, "unsupported", "左按 "+l.rest+"：坐标无法解析")
		t.emit(l.n, "review", l.cmd, l.rest)
	case x >= 300 && x <= 325 && y >= 300 && y <= 320:
		// The centred button of a one-button message window.
		t.fix(l.n, fmt.Sprintf("左按 (%d,%d) 是单按钮对话框中间的确定键，改为原生「左键」（确定或是）", x, y))
		t.emit(l.n, "button", "左键")
	case t.dialog && y >= 295 && y <= 325 && x >= 215 && x <= 265:
		// The left button of a two-button window: OK or YES.
		t.fix(l.n, fmt.Sprintf("左按 (%d,%d) 是双按钮窗口的左键，改为原生「左键」（确定或是）", x, y))
		t.emit(l.n, "button", "左键")
	case t.dialog && y >= 295 && y <= 325 && x >= 375 && x <= 425:
		t.fix(l.n, fmt.Sprintf("左按 (%d,%d) 是双按钮窗口的右键，改为原生「右键」（取消或否）", x, y))
		t.emit(l.n, "button", "右键")
	case t.dialog:
		t.note(l.n, "unsupported", fmt.Sprintf("左按 (%d,%d)：窗口里的选项位置没有原生对应", x, y))
		t.emit(l.n, "review", l.cmd, l.rest)
	default:
		t.emit(l.n, "~click", strconv.Itoa(x), strconv.Itoa(y))
	}
}

// screenTile converts a click on the 640x480 client into a tile offset from
// the player, who stands at the screen centre. A tile is 64x48 pixels: one
// step east moves (+32,-24) on screen and one step south (+32,+24).
func screenTile(sx, sy int) (int, int) {
	right, down := float64(sx-320)/32, float64(sy-240)/24
	return int(math.Round((right - down) / 2)), int(math.Round((right + down) / 2))
}

// twoStep is `二步 x y 方向`: from (x,y) take two steps in the direction.
func (t *translator) twoStep(l sourceLine) {
	f := strings.Fields(strings.NewReplacer(",", " ", "，", " ").Replace(l.rest))
	x, y, ok := point(l.rest)
	var d [2]int
	if ok && len(f) == 3 {
		d, ok = directions[f[2]]
	}
	if !ok || len(f) != 3 {
		t.note(l.n, "unsupported", "二步 "+l.rest+"：参数无法解析")
		t.emit(l.n, "review", l.cmd, l.rest)
		return
	}
	t.emit(l.n, "walkpos", strconv.Itoa(x), strconv.Itoa(y))
	t.emit(l.n, "walkpos", strconv.Itoa(x+2*d[0]), strconv.Itoa(y+2*d[1]))
}

// petMail is `宠物邮件 宠物,道具,名片`: send an idle pet (0 picks any pet that
// is neither fighting nor ridden, 1..petMailSlots names one) carrying one item
// to the n-th address card.
func (t *translator) petMail(l sourceLine) {
	a := splitArgs(l.rest)
	if len(a) != 3 || !isNumber(a[0]) || !isNumber(a[2]) || scriptNumberOf(a[2]) < 1 ||
		scriptNumberOf(a[0]) < 0 || scriptNumberOf(a[0]) > petMailSlots {
		t.note(l.n, "unsupported", "宠物邮件 "+l.rest+"：参数无法解析")
		t.emit(l.n, "review", l.cmd, l.rest)
		return
	}
	item := a[1]
	if item != "" {
		full, n := t.items(item)
		if n != 1 {
			t.note(l.n, "unsupported", "宠物邮件 道具「"+item+"」在本服道具表中不唯一或不存在")
			t.emit(l.n, "review", l.cmd, l.rest)
			return
		}
		if full != item {
			t.fix(l.n, completed(item, full))
		}
		item = full
	}
	t.emit(l.n, "petmail", a[0], item, a[2])
}

// completed describes how a partial item name was resolved.
func completed(name, full string) string {
	if floor, ok := strings.CutPrefix(full, "feather:"); ok {
		return "道具「" + name + "」是飞往地图 " + floor + " 的精灵的羽毛，按原生羽毛去向判断"
	}
	return "道具「" + name + "」按本服道具表补全为「" + full + "」"
}

// petMailSlots is the number of pet slots (CHAR_MAXPETHAVE, world.PetSlots).
const petMailSlots = 5

func scriptNumberOf(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func nextAction(lines []sourceLine, i int) string {
	for _, l := range lines[i+1:] {
		switch commands[l.cmd] {
		case "delay", "client", "timeout":
			continue
		}
		return l.cmd
	}
	return ""
}

var trailingColor = regexp.MustCompile(`(?:\s+|[,，])\d{1,2}$`)

func sayText(s string) string {
	return strings.TrimSpace(trailingColor.ReplaceAllString(strings.TrimSpace(s), ""))
}

func (t *translator) wait(l sourceLine, lines []sourceLine, i int) {
	switch l.cmd {
	case "地图":
		f, err := strconv.Atoi(strings.Trim(l.rest, ", "))
		if err != nil {
			t.note(l.n, "error", "地图编号无法解析："+l.rest)
			return
		}
		t.pending = &waitStep{step: []string{"waitmap", strconv.Itoa(f)}, kind: "地图", line: l.n}
	case "对话框":
		a := splitArgs(l.rest)
		text, row := "?", "0"
		if len(a) > 0 && a[0] != "" {
			text = a[0]
		}
		if len(a) > 1 && a[1] != "" && text != "?" {
			row = a[1]
		}
		t.pending = &waitStep{step: []string{"waitdlg", text, row}, kind: "对话框", line: l.n}
	case "听见":
		a := splitArgs(l.rest)
		heard := ""
		if len(a) > 0 {
			heard = a[0]
		}
		// `对话 X` followed by `听见 X` only waits for the server to echo the chat line.
		if heard != "" && strings.Contains(t.lastSay, heard) {
			if next := nextAction(lines, i); next != "正确跳转" && next != "错误跳转" {
				t.p.dropped["聊天回显同步"]++
				return
			}
		}
		t.unsupportedCheck(l, "等待聊天或系统消息，本服脚本运行时没有对应等待")
		t.emit(l.n, "review", "听见", heard)
	}
}

func cmp(s string) (string, bool) {
	c, ok := comparators[strings.TrimSpace(s)]
	return c, ok
}

func (t *translator) unsupportedCheck(l sourceLine, why string) {
	t.note(l.n, "unsupported", l.cmd+" "+l.rest+"："+why)
	t.cond = &condition{line: l.n, positive: func(target string) []string { return []string{"review", l.cmd, l.rest} },
		negative: func(target string) []string { return []string{"review", l.cmd, l.rest} }}
}

func (t *translator) check(l sourceLine) {
	a := splitArgs(l.rest)
	set := func(pos, neg func(string) []string) { t.cond = &condition{line: l.n, positive: pos, negative: neg} }
	compare := func(op string, subject []string, c, v string) {
		set(func(target string) []string { return append(append([]string{op}, subject...), c, v, target) },
			func(target string) []string { return append(append([]string{op}, subject...), negated[c], v, target) })
	}
	switch l.cmd {
	case "道具有", "宠物有":
		if len(a) == 1 && l.cmd == "道具有" {
			a = []string{"*", a[0]} // `道具有 名称` looks everywhere
		}
		if len(a) != 2 || a[1] == "" {
			t.unsupportedCheck(l, "参数无法解析")
			return
		}
		scope, name := a[0], a[1]
		pet := l.cmd == "宠物有"
		op := "ifitem"
		if pet {
			op = "ifpet"
		}
		if pet && strings.Contains(scope, "-") || !pet && !itemScope(scope) || pet && scope != "?" && scope != "*" && !isNumber(scope) {
			t.unsupportedCheck(l, "栏位写法无法解析")
			return
		}
		pattern := "*" + name + "*"
		if pet {
			if scope == "?" {
				scope = "*"
			}
			set(func(target string) []string { return []string{op, scope, "LIKE", pattern, target} }, nil)
			return
		}
		full, n := t.items(name)
		switch {
		case n == 0:
			t.unsupportedCheck(l, "道具名在本服道具表中不存在")
		case n == 1:
			if full != name {
				t.fix(l.n, completed(name, full))
			}
			compare(op, []string{scope}, "=", full)
		default:
			// The helper matched any item whose name contains the text.
			t.fix(l.n, fmt.Sprintf("道具「%s」在本服对应 %d 种道具，按名称包含判断", name, n))
			set(func(target string) []string { return []string{op, scope, "LIKE", pattern, target} }, nil)
		}
	case "道具数", "宠物数":
		if len(a) != 3 {
			t.unsupportedCheck(l, "参数无法解析")
			return
		}
		c, ok := cmp(a[1])
		if !ok || !isNumber(a[2]) {
			t.unsupportedCheck(l, "比较无法解析")
			return
		}
		scope := "道具"
		if l.cmd == "宠物数" {
			scope = "宠物"
		}
		subject := a[0]
		switch {
		case subject == "*" && scope == "宠物":
			// Five pet slots: count op v is free-slots op' (5-v).
			v, _ := strconv.Atoi(a[2])
			flip := map[string]string{"=": "=", "!=": "!=", "<": ">", "<=": ">=", ">": "<", ">=": "<="}[c]
			compare("check", []string{"宠物", "空位"}, flip, strconv.Itoa(5-v))
		case subject == "*" || subject == "?" || strings.Contains(subject, "-"):
			t.unsupportedCheck(l, "按栏位或任意道具计数，原生条件不支持")
		default:
			name := subject
			if scope == "道具" {
				full, n := t.items(name)
				if n != 1 {
					t.unsupportedCheck(l, "道具名在本服道具表中不唯一或不存在")
					return
				}
				name = full
			}
			compare("check", []string{scope, name}, c, a[2])
		}
	case "道具空":
		switch {
		case len(a) == 1 && (a[0] == "*" || a[0] == "?" || strings.Contains(a[0], "-")):
			compare("check", []string{"道具", "空位"}, ">", "0")
		case len(a) == 1 && isNumber(a[0]):
			compare("ifitem", []string{a[0]}, "=", "空位")
		case len(a) == 3:
			c, ok := cmp(a[1])
			if !ok || !isNumber(a[2]) {
				t.unsupportedCheck(l, "比较无法解析")
				return
			}
			compare("check", []string{"道具", "空位"}, c, a[2])
		default:
			t.unsupportedCheck(l, "参数无法解析")
		}
	case "人物状态":
		parts := strings.Split(l.rest, ";")
		if len(parts) == 2 {
			x, y := splitArgs(parts[0]), splitArgs(parts[1])
			if len(x) == 3 && len(y) == 3 && x[0] == "X坐标" && y[0] == "Y坐标" && x[1] == "==" && y[1] == "==" {
				set(func(target string) []string { return []string{"check", "座标", "=", x[2], y[2], target} },
					func(target string) []string { return []string{"check", "座标", "!=", x[2], y[2], target} })
				return
			}
		}
		if len(parts) != 1 || len(a) != 3 {
			t.unsupportedCheck(l, "多个条件同时成立，原生条件一次只查一项")
			return
		}
		field := map[string]string{"石币": "石币", "LV": "lv", "等级": "lv", "HP": "hp", "MP": "mp", "气力": "mp",
			"转生": "转生", "名称": "名称", "体力": "体力", "腕力": "腕力", "耐力": "耐力", "速度": "速度"}[strings.ToUpper(a[0])]
		if field == "" {
			field = map[string]string{"石币": "石币", "等级": "lv", "气力": "mp", "转生": "转生"}[a[0]]
		}
		c, ok := cmp(a[1])
		if field == "" || !ok {
			t.unsupportedCheck(l, "人物属性「"+a[0]+"」没有原生条件")
			return
		}
		compare("check", []string{"人物", field}, c, a[2])
	case "游戏状态":
		switch strings.TrimSpace(l.rest) {
		case "平时":
			set(func(target string) []string { return []string{"iffight", "=", "0", target} },
				func(target string) []string { return []string{"iffight", ">", "0", target} })
			t.cond.bare = []string{"waitbattle"}
		case "战斗":
			set(func(target string) []string { return []string{"iffight", ">", "0", target} },
				func(target string) []string { return []string{"iffight", "=", "0", target} })
		default:
			t.unsupportedCheck(l, "未知游戏状态")
		}
	default:
		t.unsupportedCheck(l, "原生条件没有对应项")
	}
}

// itemScope accepts the helper's item locations: * (bag and equipment), ?
// (bag), a bag slot 1..45, an equipment slot 101..109 or a range of either.
func itemScope(s string) bool {
	if s == "*" || s == "?" {
		return true
	}
	lo, hi, ranged := strings.Cut(s, "-")
	if !ranged {
		hi = lo
	}
	a, ea := strconv.Atoi(lo)
	b, eb := strconv.Atoi(hi)
	slot := func(n int) bool { return n >= 1 && n <= 45 || n >= 101 && n <= 109 }
	return ea == nil && eb == nil && slot(a) && slot(b) && a <= b && (a > 100) == (b > 100)
}

func isNumber(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil
}
