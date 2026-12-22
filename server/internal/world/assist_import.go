package world

import (
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

type reviewedAssistImport struct {
	id                 string
	legacyPosition     string
	level, targetFloor int
	encounter, ticket  int
	ticketFloor        int
	featherLanding     *activities.Point
}

const goldCaveAssistImportID = "assa-7d3e5e02c968"

// The old (25,49) waypoint is cut off from the stairs on 60055 when
// CHAR_walk_move checks both sides of diagonal steps. Follow the eastern
// corridor to the same exit. Keep the source and checkpoint offsets intact.
func goldCaveWaypoint(id string, code [][]string, pc int) (activities.Point, bool) {
	if (id != goldCaveAssistImportID && id != goldCaptureScriptID) || pc < 2 || pc+2 >= len(code) ||
		!slices.Equal(code[pc], []string{"walkpos", "25", "49"}) ||
		!slices.Equal(code[pc-2], []string{"waitmap", "60055"}) ||
		!slices.Equal(code[pc-1], []string{"walkpos", "27", "74"}) ||
		!slices.Equal(code[pc+1], []string{"walkpos", "35", "34"}) ||
		!slices.Equal(code[pc+2], []string{"waitmap", "60056"}) {
		return activities.Point{}, false
	}
	return activities.Point{48, 49}, true
}

const northChinuiID = "assa-77996c3b5f30"

// This transport ends at Chinui (42,75). The legacy client faces southwest
// there without a dialogue or reply. The resident interpreter would instead
// try to talk to an NPC on the empty tile. Keep source offsets for resumes.
func normalizeChinuiArrival(p *activities.Script) {
	if p.ID != northChinuiID || p.Category != "任务" || p.Unavailable != "" || p.Composite() || p.Goal != nil ||
		fmt.Sprintf("%x", experienceSourceVersion(p)) != "b7cedced2170b177581a78d4255c2dd7c43b47befc3fad91fcb46c0113c93e41" {
		return
	}
	p.Code[33] = nil // w 0 0 西南
	p.Code[42] = nil // unreachable walkpos without coordinates after end
	p.Category = "交通"
	p.Purpose = "从北岛关卡步行至奇努伊村（42,75），到达后停止。"
}

var reviewedAssistImports = []reviewedAssistImport{
	{id: northChinuiID, level: 1, targetFloor: 6000},
	{id: "assa-045689aa0393", level: 1, targetFloor: 1300},
	{id: "assa-92454cde2912", level: 1, targetFloor: 6000},
	{id: goldCaveAssistImportID, level: 120, targetFloor: 60054, encounter: 875, ticket: 20148, ticketFloor: 7000},
	{id: "assa-1569c67c9931", level: 1, targetFloor: 1400, featherLanding: &activities.Point{74, 104}},
	{id: "assa-9202d16d1228", level: 1, targetFloor: 3000, featherLanding: &activities.Point{94, 97}},
	{id: "assa-e341525a2d93", level: 1, targetFloor: 3100, featherLanding: &activities.Point{81, 70}},
	{id: "assa-be5b269fdd24", level: 1, targetFloor: 3300, featherLanding: &activities.Point{69, 51}},
	{id: "assa-46cdd356c515", level: 1, targetFloor: 4000, featherLanding: &activities.Point{66, 55}},
	{id: "assa-1d470e284715", legacyPosition: "11", level: 1, targetFloor: 3400, featherLanding: &activities.Point{63, 48}},
	{id: "assa-300c71770c6d", legacyPosition: "2", level: 1, targetFloor: 1100, featherLanding: &activities.Point{48, 91}},
	{id: "assa-58506317abd9", legacyPosition: "12", level: 1, targetFloor: 5000, featherLanding: &activities.Point{45, 53}},
	{id: "assa-6a988a8ca6be", legacyPosition: "5", level: 1, targetFloor: 1000, featherLanding: &activities.Point{92, 99}},
	{id: "assa-5a928d8f0162", legacyPosition: "4", level: 1, targetFloor: 1300, featherLanding: &activities.Point{27, 23}},
	{id: "assa-eb08a6f71962", legacyPosition: "9", level: 1, targetFloor: 3300, featherLanding: &activities.Point{69, 51}},
	{id: "assa-ab7daf9bc9ff", legacyPosition: "7", level: 1, targetFloor: 3000, featherLanding: &activities.Point{94, 97}},
	{id: "assa-67e5eaada633", legacyPosition: "5", level: 1, targetFloor: 1000, featherLanding: &activities.Point{92, 99}},
}

func (w *World) loadImportedAssistRoutes(programs []*activities.Script) {
	w.importedAssistRoutes = make(map[string]residentTrainingDestination)
	for _, spec := range reviewedAssistImports {
		i := slices.IndexFunc(programs, func(program *activities.Script) bool { return program.ID == spec.id })
		if i < 0 {
			continue
		}
		route, err := w.compileImportedAssistRoute(programs[i], spec)
		if err != nil {
			w.log.Warn("旧脚本不能用于真人路线", "script", spec.id, "error", err)
			continue
		}
		w.importedAssistRoutes[spec.id] = residentTrainingDestination{name: route.Title, level: route.Level,
			floor: route.Destination.Floor, anchor: aiWaypoint{x: route.Destination.At[0], y: route.Destination.At[1]}, script: route}
	}
	for _, p := range programs {
		if isSeaPass(p.ID) {
			w.loadSeaPass(p)
		}
	}
	count := len(w.importedAssistRoutes)
	w.loadImportedAssistCraft(programs)
	w.log.Info("真人导入路线已核对", "routes", count, "crafts", len(w.importedAssistRoutes)-count)
}

func (w *World) compileImportedAssistRoute(program *activities.Script, spec reviewedAssistImport) (*activities.NativeRoute, error) {
	if program.Unavailable != "" || program.Floor <= 0 {
		return nil, fmt.Errorf("来源标记为不可用或缺少入口")
	}
	route := &activities.NativeRoute{ID: program.ID, Title: program.Title, Purpose: program.Purpose, Level: spec.level}
	var code [][]string
	for _, line := range program.Code {
		if len(line) > 0 {
			code = append(code, line)
		}
	}
	floor, at := program.Floor, program.Anchor
	if spec.ticket > 0 {
		def := w.game.Items[spec.ticket]
		if def == nil || def.Name != program.StartItem || !validAssistTicket(def, spec.ticketFloor) || len(code) < 5 ||
			!slices.Equal(code[0], []string{"set", "自动逃跑", "1"}) ||
			!slices.Equal(code[1], []string{"ifmap", fmt.Sprint(spec.ticketFloor), "+2"}) ||
			!slices.Equal(code[2], []string{"useitem", def.Name}) ||
			!slices.Equal(code[3], []string{"waitmap", fmt.Sprint(spec.ticketFloor)}) {
			return nil, fmt.Errorf("机票、目的机场或起步分支与已核对版本不符")
		}
		route.Steps = append(route.Steps, activities.NativeRouteStep{Floor: floor, To: spec.ticketFloor,
			At: at, Item: def.ID, Action: activities.RouteUseTicket, Note: "使用「" + def.Name + "」前往机场"})
		route.WildBattles = activities.RouteEscapeWild
		floor, code = spec.ticketFloor, code[4:]
	} else if spec.featherLanding != nil {
		var ok bool
		code, ok = w.importFeatherDeparture(program, code, spec)
		if !ok {
			return nil, fmt.Errorf("购买、羽毛或落点与已核对的村际路线不符")
		}
		route.Steps = append(route.Steps, activities.NativeRouteStep{Floor: floor, To: spec.targetFloor,
			At: at, Action: activities.RouteUseFeather, Note: "使用通往目的村庄的精灵羽毛，需要时到原生商店购买"})
		floor, at = spec.targetFloor, *spec.featherLanding
	} else if program.StartItem != "" || program.StartFeather > 0 || len(program.RequiredItems) > 0 {
		return nil, fmt.Errorf("路线出现未经核对的启程条件")
	}
	return w.compileImportedAssistWalks(route, spec, code, floor, at)
}

func (w *World) compileImportedAssistWalks(route *activities.NativeRoute, spec reviewedAssistImport, code [][]string, floor int, at activities.Point) (*activities.NativeRoute, error) {
	ended := false
	for i, line := range code {
		switch line[0] {
		case "label":
			if len(line) != 2 {
				return nil, fmt.Errorf("无效的路线标记")
			}
		case "delay", "set":
			if line[0] == "delay" && len(line) != 2 || line[0] == "set" && !slices.Equal(line, []string{"set", "走路步伐", "1"}) {
				return nil, fmt.Errorf("未经核对的路线设置")
			}
		case "waitmap":
			if scriptNumber(scriptArg(line, 1)) != floor {
				return nil, fmt.Errorf("地图确认和原生入口不一致")
			}
		case "walkpos":
			point, ok := scriptPoint(line[1:])
			if detour, use := goldCaveWaypoint(route.ID, code, i); use && floor == 60055 {
				point = detour
			}
			f := w.game.Floors[floor]
			if ended || len(line) != 3 || !ok || f == nil || !w.game.Tiles.Walkable(f, point[0], point[1]) {
				return nil, fmt.Errorf("地图 %d 坐标 %v 无法用于路线", floor, point)
			}
			step := activities.NativeRouteStep{Floor: floor, At: point, Action: activities.RouteWalk}
			at = point
			if warp, ok := w.game.WarpAt(floor, point[0], point[1]); ok {
				next := i + 1
				for next < len(code) && code[next][0] == "delay" {
					next++
				}
				if warp.Free != "" || next == len(code) || code[next][0] != "waitmap" || scriptNumber(scriptArg(code[next], 1)) != warp.ToFloor {
					return nil, fmt.Errorf("地图 %d 坐标 %v 缺少匹配的固定出口确认", floor, point)
				}
				step.Action, step.To = activities.RouteWarp, warp.ToFloor
				floor, at = warp.ToFloor, activities.Point{warp.ToX, warp.ToY}
			}
			route.Steps = append(route.Steps, step)
		case "end":
			ended = true
		default:
			return nil, fmt.Errorf("未经核对的动作 %s", line[0])
		}
	}
	if !ended || floor != spec.targetFloor || len(route.Steps) == 0 {
		return nil, fmt.Errorf("路线缺少已核对的终点")
	}
	if spec.encounter != 0 {
		if w.game.Battle == nil {
			return nil, fmt.Errorf("没有原生遇敌资料")
		}
		area := w.game.Battle.AreaAt(floor, at[0], at[1])
		if area == nil || area.Index != spec.encounter || area.ProbMax <= 0 {
			return nil, fmt.Errorf("终点遇敌区和已核对版本不符")
		}
	}
	route.Destination = activities.RouteDestination{Floor: floor, At: at, Encounter: spec.encounter}
	return route, nil
}

func (w *World) importFeatherDeparture(program *activities.Script, code [][]string, spec reviewedAssistImport) ([][]string, bool) {
	wanted := fmt.Sprintf("feather:%d", spec.targetFloor)
	if program.Floor != fishingVillage || program.StartFeather != spec.targetFloor || program.StartItem != "" || len(program.RequiredItems) != 0 {
		return nil, false
	}
	// These imported scripts select the merchant through fixed dialogue rows.
	// Match that reviewed pattern, then use the server's current native offer.
	prefix := featherPurchaseSteps(wanted)
	if len(code) <= len(prefix) || !slices.EqualFunc(code[:len(prefix)], prefix, slices.Equal[[]string]) {
		return nil, false
	}
	landing := *spec.featherLanding
	for _, def := range w.game.Items {
		if def == nil || !scriptItemMatches(def, def.Name, wanted) || !validAssistTicket(def, spec.targetFloor) {
			continue
		}
		args := strings.Fields(def.Argument)
		if landing == (activities.Point{scriptNumber(args[2]), scriptNumber(args[3])}) {
			return code[len(prefix):], true
		}
	}
	return nil, false
}

func validAssistTicket(def *data.ItemDef, floor int) bool {
	fields := strings.Fields(def.Argument)
	return def.Field != 1 && def.UseFunc == "ITEM_useWarp" && len(fields) >= 4 && scriptNumber(fields[1]) == floor
}

func featherPurchaseSteps(wanted string) [][]string {
	return [][]string{
		{"label", "s"}, {"log", "1"}, {"delay", "1000"}, {"waitmap", "2000", "3", "s"}, {"delay", "500"},
		{"walkpos", "64", "58"}, {"walkpos", "60", "58"}, {"walkpos", "60", "63"}, {"walkpos", "64", "63"},
		{"walkpos", "67", "63"}, {"w", "67", "63", "A"}, {"waitdlg", "巫女", "1", "s"}, {"button", "1"}, {"delay", "500"},
		{"buy", wanted, "1"}, {"waititem", "?", wanted, "3", "-1"}, {"useitem", wanted},
	}
}

// Only rewrite the reviewed direct flights, keeping every instruction offset.
// A number in an unrelated quest may describe a completely different shop.
func normalizeLegacyFlight(p *activities.Script) {
	if p.Floor != fishingVillage || p.Anchor != (activities.Point{64, 58}) || p.Category != "任务" || p.StartFeather != 0 || p.StartItem != "" || p.Unavailable != "" || p.Composite() || p.Goal != nil || len(p.RequiredItems) != 0 {
		return
	}
	for _, spec := range reviewedAssistImports {
		if spec.legacyPosition == "" || spec.id != p.ID {
			continue
		}
		wanted := fmt.Sprintf("feather:%d", spec.targetFloor)
		fixed := featherPurchaseSteps(wanted)
		old := slices.Clone(fixed)
		old[14] = []string{"buy", spec.legacyPosition, "1"}
		wait := "3"
		if spec.targetFloor == 1300 {
			wait = "2"
		}
		old[15] = []string{"waititem", "?", "精灵的羽毛", wait, "-1"}
		old[16] = []string{"useitem", "精灵的羽毛"}
		if spec.targetFloor != 3400 {
			old = append(old, []string{"waitmap", fmt.Sprint(spec.targetFloor), "3", "s"})
		}
		old = append(old, []string{"end"})
		var indexes []int
		for i, line := range p.Code {
			if len(line) == 0 {
				continue
			}
			if len(indexes) >= len(old) || !slices.Equal(line, old[len(indexes)]) {
				return
			}
			indexes = append(indexes, i)
		}
		if len(indexes) != len(old) {
			return
		}
		for i := 14; i <= 16; i++ {
			p.Code[indexes[i]] = fixed[i]
		}
		p.Category = "交通"
		p.StartFeather = spec.targetFloor
		return
	}
}
