package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"sa/server/internal/data"
)

// world is the part of the server data a translated script is checked against.
type world struct {
	floors   map[int]*data.Floor
	walkable func(f *data.Floor, x, y int) bool
	warps    map[int]map[[2]int]data.Warp
	npcs     map[int][]data.NPC
	keywords map[int]map[[2]int]map[string]bool // floor → NPC position → ExChangeMan keywords
}

func newWorld(g *data.Game) *world {
	w := &world{floors: g.Floors, walkable: func(f *data.Floor, x, y int) bool { return g.Tiles.Walkable(f, x, y) },
		warps: g.Warps, npcs: g.NPCs, keywords: map[int]map[[2]int]map[string]bool{}}
	for floor, list := range g.NPCs {
		for _, n := range list {
			if n.Function != "ExChangeMan" {
				continue
			}
			for _, segment := range strings.Split(n.Arg, "EventEnd") {
				if key, ok := data.ArgField(segment, "KeyWord"); ok && key != "" {
					if w.keywords[floor] == nil {
						w.keywords[floor] = map[[2]int]map[string]bool{}
					}
					at := [2]int{n.X, n.Y}
					if w.keywords[floor][at] == nil {
						w.keywords[floor][at] = map[string]bool{}
					}
					w.keywords[floor][at][key] = true
				}
			}
		}
	}
	return w
}

// report is the validation result of one script.
type report struct {
	Maps, MissingMaps         []int
	Coords, BadCoords         int
	Warps, BadWarps           int
	Talks, TalkNoNPC          int
	Keywords                  int
	Dialogs, DialogUnverified int
	TalkHints                 []string // diagnostic only, never used for script generation
	Transitions, Unexplained  int
	Unsupported               map[string]int
	Errors, Warnings, Repairs []finding
	Floors                    []int    // ordered distinct floor sequence
	Gates                     []string // NPCs that let the route through on conditions
	Points                    [][3]int // floor, x, y of the walked coordinates
	Start                     *startPoint
}

func (r *report) status() string {
	switch {
	case len(r.MissingMaps) > 0 || len(r.Errors) > 0:
		return "broken"
	case len(r.Unsupported) > 0:
		return "unsupported"
	case len(r.Repairs) > 0 || len(r.Warnings) > 0:
		return "fixable"
	}
	return "ok"
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func chebyshev(ax, ay, bx, by int) int { return max(abs(ax-bx), abs(ay-by)) }

// nextFloor returns the floor asserted by the first step after pc that is
// not a delay, mirroring the runtime's check for a warp's destination.
func nextFloor(steps [][]string, pc int) int {
	for _, s := range steps[pc+1:] {
		if len(s) == 0 || s[0] == "delay" || s[0] == "~say" {
			continue
		}
		if s[0] == "waitmap" {
			n, _ := strconv.Atoi(s[1])
			return n
		}
		return 0
	}
	return 0
}

func (w *world) npcText(n *data.NPC) string {
	var b strings.Builder
	b.WriteString(n.Name)
	b.WriteString(n.Text)
	b.WriteString(n.Arg)
	for _, win := range n.Windows {
		b.WriteString(win.Message)
	}
	return b.String()
}

// Some helpers speak to a nearby NPC without an explicit facing instruction.
// Only infer a target for a walk → speech → dialog sequence at a fixed NPC.
// A label, previous interaction, or even a dropped instruction breaks the chain.
func (w *world) implicitTalk(steps [][]string, pc, floor, x, y int) *data.NPC {
	prev, next := pc-1, pc+1
	for prev >= 0 && len(steps[prev]) > 0 && steps[prev][0] == "delay" {
		prev--
	}
	for next < len(steps) && len(steps[next]) > 0 && steps[next][0] == "delay" {
		next++
	}
	if prev < 0 || len(steps[prev]) == 0 || steps[prev][0] != "walkpos" || next >= len(steps) || len(steps[next]) == 0 {
		return nil
	}
	response := steps[next]
	if response[0] != "button" && response[0] != "waitdlg" {
		return nil
	}
	var target *data.NPC
	for i := range w.npcs[floor] {
		n := &w.npcs[floor][i]
		if chebyshev(x, y, n.X, n.Y) != 1 {
			continue
		}
		if target != nil || n.Feature != "" || n.X1 != n.X2 || n.Y1 != n.Y2 || n.CreateNum > 1 ||
			n.Function != "WarpMan" && n.Function != "ExChangeMan" {
			return nil
		}
		target = n
	}
	if target == nil || len(w.keywords[floor][[2]int{target.X, target.Y}]) > 0 {
		return nil
	}
	if response[0] == "waitdlg" && (len(response) < 2 || response[1] != "?" && !strings.Contains(w.npcText(target), response[1])) {
		return nil
	}
	if target.Function == "WarpMan" {
		// Check the asserted destination even when the script waits for
		// the gate's message before confirming.
		if response[0] == "waitdlg" {
			for next++; next < len(steps) && len(steps[next]) > 0 && steps[next][0] == "delay"; next++ {
			}
			if next >= len(steps) || len(steps[next]) == 0 || steps[next][0] != "button" {
				return nil
			}
		}
		warp, _ := data.ArgField(target.Arg, "WARP")
		if want := nextFloor(steps, next); want != 0 && want != atoi(strings.Split(warp, ","), 0) {
			return nil
		}
	}
	return target
}

// validate checks the translated program against the server data and
// repairs what has a single unambiguous native answer: a coordinate next to a
// walkable tile, a warp one tile off, and chat lines that are NPC keywords.
func (w *world) validate(p *program) *report {
	r := &report{Unsupported: map[string]int{}, Repairs: append([]finding{}, p.fixes...)}
	for _, n := range p.notes {
		switch n.Kind {
		case "unsupported":
			cmd, _, _ := strings.Cut(n.Detail, " ")
			cmd, _, _ = strings.Cut(cmd, "「")
			r.Unsupported[cmd]++
		case "error":
			r.Errors = append(r.Errors, n)
		case "warn", "runtime":
			r.Warnings = append(r.Warnings, n)
		}
	}
	r.Start = p.start
	seen := map[int]bool{}
	floor, x, y, known := 0, 0, 0, false
	if p.start != nil {
		floor, x, y, known = p.start.floor, p.start.x, p.start.y, true
	}
	var npc *data.NPC
	var cause string // what may have changed the map since the last floor assertion
	warpTo := 0
	uncertain := false // a label may be reached from another map; the linear floor is a guess
	insert := map[int][][]string{}
	addFloor := func(f int) {
		if len(r.Floors) == 0 || r.Floors[len(r.Floors)-1] != f {
			r.Floors = append(r.Floors, f)
		}
	}
	for pc, s := range p.steps {
		if len(s) == 0 {
			continue
		}
		line := p.lines[pc]
		errf := func(format string, a ...any) {
			if uncertain {
				r.Warnings = append(r.Warnings, finding{line, "warn", "（跳转标记后的地图上下文不确定）" + fmt.Sprintf(format, a...)})
				return
			}
			r.Errors = append(r.Errors, finding{line, "error", fmt.Sprintf(format, a...)})
		}
		warnf := func(format string, a ...any) {
			r.Warnings = append(r.Warnings, finding{line, "warn", fmt.Sprintf(format, a...)})
		}
		repair := func(format string, a ...any) {
			r.Repairs = append(r.Repairs, finding{line, "repair", fmt.Sprintf(format, a...)})
		}
		f := w.floors[floor]
		switch s[0] {
		case "waitmap":
			n, _ := strconv.Atoi(s[1])
			if !seen[n] {
				seen[n] = true
				r.Maps = append(r.Maps, n)
				if w.floors[n] == nil {
					r.MissingMaps = append(r.MissingMaps, n)
				}
			}
			if floor != 0 && n != floor {
				r.Transitions++
				switch {
				case warpTo == n:
				case cause != "":
				default:
					r.Unexplained++
				}
			}
			if n != floor {
				known = known && warpTo == n
			}
			floor, warpTo, cause, uncertain = n, 0, "", false
			addFloor(n)
		case "label":
			if !strings.HasPrefix(s[1], "~s2-") {
				uncertain = true
			}
		case "walkpos", "chmap":
			px, _ := strconv.Atoi(s[1])
			py, _ := strconv.Atoi(s[2])
			fromX, fromY, fromKnown := x, y, known
			x, y, known = px, py, true
			if f == nil {
				continue
			}
			r.Points = append(r.Points, [3]int{floor, px, py})
			if gate := w.gateKeeper(floor, px, py); gate != nil {
				// A gatekeeper stands on the warp: the native way through is
				// to talk to it and confirm, subject to its conditions.
				warp, _ := data.ArgField(gate.Arg, "WARP")
				to := strings.Split(warp, ",")
				toFloor, toX, toY := atoi(to, 0), atoi(to, 1), atoi(to, 2)
				want := nextFloor(p.steps, pc)
				free, _ := data.ArgField(gate.Arg, "FREE")
				switch {
				case toFloor == 0 || want != 0 && want != toFloor:
					r.BadWarps++
					errf("(%d,%d) 的守门 NPC「%s」通往 %d，脚本随后确认的是 %d", px, py, gate.Name, toFloor, want)
					continue
				}
				var extra [][]string
				if !fromKnown || chebyshev(fromX, fromY, px, py) != 1 {
					// Stand next to the gatekeeper first, on the side the route comes from.
					best, bx, by := -1, 0, 0
					for dy := -1; dy <= 1; dy++ {
						for dx := -1; dx <= 1; dx++ {
							nx, ny := px+dx, py+dy
							if _, warp := w.warps[floor][[2]int{nx, ny}]; warp || dx == 0 && dy == 0 || !w.walkable(f, nx, ny) {
								continue
							}
							d := abs(dx) + abs(dy)
							if fromKnown {
								d = 4*chebyshev(fromX, fromY, nx, ny) + abs(fromX-nx) + abs(fromY-ny)
							}
							if best < 0 || d < best {
								best, bx, by = d, nx, ny
							}
						}
					}
					if best < 0 {
						r.BadWarps++
						errf("(%d,%d) 站着守门 NPC「%s」，旁边没有可站的格子", px, py, gate.Name)
						continue
					}
					p.steps[pc] = []string{"walkpos", strconv.Itoa(bx), strconv.Itoa(by)}
					extra = append(extra, []string{"talk", strconv.Itoa(px), strconv.Itoa(py)})
					fromX, fromY = bx, by
				} else {
					p.steps[pc] = []string{"talk", strconv.Itoa(px), strconv.Itoa(py)}
				}
				r.Warps++
				r.Gates = append(r.Gates, gate.Name+"："+free)
				extra = append(extra, []string{"button", "左键"})
				if want == 0 {
					extra = append(extra, []string{"waitmap", strconv.Itoa(toFloor)})
					floor, x, y, uncertain, warpTo = toFloor, toX, toY, false, 0
					if !seen[floor] {
						seen[floor] = true
						r.Maps = append(r.Maps, floor)
					}
					addFloor(floor)
				} else {
					x, y, warpTo, cause = fromX, fromY, toFloor, "talk"
				}
				insert[pc] = extra
				repair("(%d,%d) 的传送点上站着「%s」，改为对话并确认通行（本服条件 %s）", px, py, gate.Name, free)
				continue
			}
			if s[0] == "chmap" {
				r.Warps++
			} else {
				r.Coords++
			}
			want := nextFloor(p.steps, pc)
			warp, isWarp := w.warps[floor][[2]int{px, py}]
			if s[0] == "chmap" || isWarp && want != 0 {
				if isWarp && warp.Free == "" && (want == 0 || warp.ToFloor == want) {
					warpTo = warp.ToFloor
					if want == 0 {
						// The native runtime confirms every warp with the next map.
						insert[pc] = [][]string{{"waitmap", strconv.Itoa(warp.ToFloor)}}
						repair("切换地图 (%d,%d) 后补上本服传送去向「地图 %d」", px, py, warp.ToFloor)
						floor, x, y, uncertain, warpTo = warp.ToFloor, warp.ToX, warp.ToY, false, 0
						if !seen[floor] {
							seen[floor] = true
							r.Maps = append(r.Maps, floor)
						}
						addFloor(floor)
					}
					continue
				}
				if isWarp && warp.Free != "" {
					errf("(%d,%d) 是按条件选择目的地的传送点，原生脚本不支持", px, py)
					r.BadWarps++
					continue
				}
				// A warp one tile away that leads to the asserted floor.
				found := false
				for dy := -1; dy <= 1 && !found; dy++ {
					for dx := -1; dx <= 1 && !found; dx++ {
						if near, ok := w.warps[floor][[2]int{px + dx, py + dy}]; ok && near.Free == "" && want != 0 && near.ToFloor == want {
							s[1], s[2] = strconv.Itoa(px+dx), strconv.Itoa(py+dy)
							x, y = px+dx, py+dy
							warpTo, found = near.ToFloor, true
							repair("传送点 (%d,%d) 按本服数据改为 (%d,%d) → 地图 %d", px, py, px+dx, py+dy, want)
						}
					}
				}
				if !found {
					r.BadWarps++
					if isWarp {
						errf("(%d,%d) 的本服传送点通往 %d，脚本随后确认的是 %d", px, py, warp.ToFloor, want)
					} else if want == 0 {
						errf("切换地图 (%d,%d) 在地图 %d 上没有本服传送点", px, py, floor)
					} else {
						errf("切换地图 (%d,%d) 在地图 %d 上没有通往 %d 的本服传送点", px, py, floor, want)
					}
				}
				continue
			}
			if isWarp && warp.Free == "" {
				// Stepping on a warp: the native runtime needs the next map confirmed.
				insert[pc] = [][]string{{"waitmap", strconv.Itoa(warp.ToFloor)}}
				repair("坐标 (%d,%d) 是本服通往 %d 的传送点，补上「地图 %d」", px, py, warp.ToFloor, warp.ToFloor)
				floor, x, y, uncertain, warpTo = warp.ToFloor, warp.ToX, warp.ToY, false, 0
				if !seen[floor] {
					seen[floor] = true
					r.Maps = append(r.Maps, floor)
				}
				addFloor(floor)
				continue
			}
			if isWarp {
				errf("坐标 (%d,%d) 是按条件选择目的地的传送点，原生脚本不支持", px, py)
				r.BadCoords++
				continue
			}
			if !f.In(px, py) {
				r.BadCoords++
				errf("坐标 (%d,%d) 超出地图 %d 的范围 %dx%d", px, py, floor, f.W, f.H)
				continue
			}
			if w.walkable(f, px, py) {
				continue
			}
			best, bx, by := 99, 0, 0
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					nx, ny := px+dx, py+dy
					if _, warp := w.warps[floor][[2]int{nx, ny}]; !warp && w.walkable(f, nx, ny) && abs(dx)+abs(dy) < best {
						best, bx, by = abs(dx)+abs(dy), nx, ny
					}
				}
			}
			if best == 99 {
				r.BadCoords++
				errf("坐标 (%d,%d) 在地图 %d 上不可走，附近也没有可走格", px, py, floor)
				continue
			}
			s[1], s[2] = strconv.Itoa(bx), strconv.Itoa(by)
			x, y = bx, by
			repair("坐标 (%d,%d) 不可走，改为相邻可走格 (%d,%d)", px, py, bx, by)
		case "w":
			// The translator marks whether a dialog follows; a library step has no marker.
			required := len(s) < 5 || s[4] == "required"
			s = s[:4]
			p.steps[pc] = s
			r.Talks++
			cause = "talk"
			npc = nil
			if f == nil || !known {
				if !required {
					p.steps[pc] = nil
					r.Talks--
					continue
				}
				warnf("对话前位置未知，NPC 无法核对")
				continue
			}
			d := directions[s[3]]
			tx, ty := x+d[0], y+d[1]
			var inRect *data.NPC
			for i := range w.npcs[floor] {
				n := &w.npcs[floor][i]
				if n.X == tx && n.Y == ty {
					npc = n
					break
				}
				if inRect == nil && tx >= n.X1 && tx <= n.X2 && ty >= n.Y1 && ty <= n.Y2 && chebyshev(n.X, n.Y, x, y) == 1 {
					inRect = n
				}
			}
			if npc == nil && inRect != nil {
				npc = inRect
				nd := [2]int{sign(inRect.X - x), sign(inRect.Y - y)}
				s[3] = directionName(nd)
				repair("朝%s没有 NPC，改为朝%s与相邻的「%s」(%d,%d) 对话", directionName(d), s[3], inRect.Name, inRect.X, inRect.Y)
			}
			if npc != nil && npc.Function == "WarpMan" {
				r.Gates = append(r.Gates, npc.Name+"："+gateCondition(npc.Arg))
			}
			if npc == nil {
				// Across a counter the NPC stands two tiles away.
				for i := range w.npcs[floor] {
					n := &w.npcs[floor][i]
					if n.X == x+2*d[0] && n.Y == y+2*d[1] {
						npc = n
						break
					}
				}
				switch {
				case npc != nil && (npc.Function == "ItemShop" || npc.Function == "PoolItemShop"):
					p.steps[pc] = []string{"talk", strconv.Itoa(npc.X), strconv.Itoa(npc.Y)}
					repair("隔柜台与「%s」(%d,%d) 对话", npc.Name, npc.X, npc.Y)
				case !required:
					// Facing and chatting without a dialog to answer is decoration.
					p.steps[pc] = nil
					r.Talks--
					npc = nil
				case npc != nil:
					r.TalkNoNPC++
					errf("(%d,%d) 朝%s隔一格才是「%s」，本服需站到相邻格对话", x, y, directionName(d), npc.Name)
				default:
					r.TalkNoNPC++
					errf("(%d,%d) 朝%s在地图 %d 上没有 NPC", x, y, directionName(d), floor)
				}
			}
		case "~say":
			text := s[1]
			p.steps[pc] = nil
			if text == "" || f == nil {
				continue
			}
			matched := false
			for at, words := range w.keywords[floor] {
				if words[text] && (!known || chebyshev(at[0], at[1], x, y) <= 1) {
					matched = true
					break
				}
			}
			if !matched {
				// A local hint immediately before a pause is for the operator.
				// Never send it as chat or treat it as an NPC response.
				if pc+1 < len(p.steps) && len(p.steps[pc+1]) == 1 && p.steps[pc+1][0] == "pause" {
					hint := []rune(strings.Join(strings.Fields(text), " "))
					if len(hint) > 0 {
						p.steps[pc+1] = []string{"pause", string(hint[:min(len(hint), 120)])}
					}
				}
				if !known || uncertain {
					continue
				}
				target := w.implicitTalk(p.steps, pc, floor, x, y)
				if target == nil {
					continue // ordinary chat or advertisement
				}
				// Even opening an exchange dialog can remove items. Never
				// turn a hint into a talk or approve the following button.
				r.TalkHints = append(r.TalkHints, fmt.Sprintf("行%d 地图%d 「%s」(%d,%d) %s", line, floor, target.Name, target.X, target.Y, target.Function))
				continue
			}
			r.Keywords++
			cause = "talk"
			p.steps[pc] = []string{"npc_keyword", text}
			// The keyword itself faces and talks to the NPC.
			for i := pc - 1; i >= 0; i-- {
				if len(p.steps[i]) == 0 || p.steps[i][0] == "delay" {
					continue
				}
				if p.steps[i][0] == "w" {
					p.steps[i] = nil
					r.Talks--
				}
				break
			}
		case "waitdlg":
			r.Dialogs++
			if s[1] == "?" {
				continue
			}
			if npc == nil || !strings.Contains(w.npcText(npc), s[1]) {
				r.DialogUnverified++
				warnf("对话框「%s」未能在本服 NPC 数据里找到", s[1])
			}
		case "~click":
			sx, _ := strconv.Atoi(s[1])
			sy, _ := strconv.Atoi(s[2])
			if f == nil || !known {
				p.steps[pc] = []string{"review", "左按", s[1] + " " + s[2]}
				r.Unsupported["左按"]++
				continue
			}
			dx, dy := screenTile(sx, sy)
			want := nextFloor(p.steps, pc)
			// The client walks straight toward the clicked tile; the first
			// fixed warp on that line is where the click really leads.
			n := max(abs(dx), abs(dy))
			resolved := false
			for i := 1; i <= n && !resolved; i++ {
				tx := x + int(math.Round(float64(i*dx)/float64(n)))
				ty := y + int(math.Round(float64(i*dy)/float64(n)))
				warp, ok := w.warps[floor][[2]int{tx, ty}]
				if !ok || warp.Free != "" || want != 0 && warp.ToFloor != want {
					continue
				}
				p.steps[pc] = []string{"chmap", strconv.Itoa(tx), strconv.Itoa(ty)}
				r.Warps++
				resolved = true
				if want == 0 {
					insert[pc] = [][]string{{"waitmap", strconv.Itoa(warp.ToFloor)}}
					floor, x, y, uncertain, warpTo = warp.ToFloor, warp.ToX, warp.ToY, false, 0
					if !seen[floor] {
						seen[floor] = true
						r.Maps = append(r.Maps, floor)
					}
					addFloor(floor)
				} else {
					warpTo = warp.ToFloor
				}
				repair("左按 (%d,%d) 朝 (%d,%d) 走上本服传送点 (%d,%d) → 地图 %d", sx, sy, x+dx, y+dy, tx, ty, warp.ToFloor)
			}
			if resolved {
				continue
			}
			tx, ty := x+dx, y+dy
			if n > 0 && f.In(tx, ty) && w.walkable(f, tx, ty) {
				p.steps[pc] = []string{"walkpos", strconv.Itoa(tx), strconv.Itoa(ty)}
				r.Coords++
				repair("左按 (%d,%d) 是点地移动，改为走到 (%d,%d)", sx, sy, tx, ty)
				x, y = tx, ty
				continue
			}
			p.steps[pc] = []string{"review", "左按", s[1] + " " + s[2]}
			r.Unsupported["左按"]++
		case "useitem":
			cause = "item"
		case "log":
			cause, known, floor = "logout", false, 0
		case "button", "npc_keyword", "talk":
			cause = "talk"
		case "review":
			// already counted from translation notes
		}
	}
	if len(insert) > 0 {
		var steps [][]string
		var lines []int
		for pc, s := range p.steps {
			steps, lines = append(steps, s), append(lines, p.lines[pc])
			for _, extra := range insert[pc] {
				steps, lines = append(steps, extra), append(lines, p.lines[pc])
			}
		}
		p.steps, p.lines = steps, lines
	}
	if r.Unexplained > 0 {
		r.Warnings = append(r.Warnings, finding{0, "warn", fmt.Sprintf("%d 次换图没有找到对应的传送、对话或道具", r.Unexplained)})
	}
	return r
}

// gateCondition is the native condition under which a warp NPC lets the
// route through. A _NEW_WARPMAN NPC checks its TALKEVENT blocks in order and
// warps on the first one that passes, so its condition is their union (the
// "," alternative of the FREE syntax); its leading NOFREE block only talks.
func gateCondition(arg string) string {
	if !strings.Contains(arg, "NEWWARPMAN") {
		free, _ := data.ArgField(arg, "FREE")
		return free
	}
	var groups []string
	for _, block := range strings.Split(arg, "OVER") {
		if !strings.Contains(block, "TALKEVENT") {
			continue
		}
		if free, ok := data.ArgField(block, "FREE"); ok && free != "" {
			groups = append(groups, free)
		}
	}
	return strings.Join(groups, ",")
}

// gateKeeper is a warp NPC standing on a warp tile.
func (w *world) gateKeeper(floor, x, y int) *data.NPC {
	if _, warp := w.warps[floor][[2]int{x, y}]; !warp {
		return nil
	}
	for i := range w.npcs[floor] {
		if n := &w.npcs[floor][i]; n.X == x && n.Y == y && n.Function == "WarpMan" && !strings.Contains(n.Arg, "NEWWARPMAN") {
			return n
		}
	}
	return nil
}

func atoi(parts []string, i int) int {
	if i >= len(parts) {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(parts[i]))
	return n
}

func sign(v int) int {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}

func directionName(d [2]int) string {
	for name, v := range directions {
		if v == d {
			return name
		}
	}
	return "?"
}
