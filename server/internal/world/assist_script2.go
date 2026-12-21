package world

import (
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Imported script programs that carry a contract open to the human assist
// panel (#532): a program whose steps are walks, native exits, map waits and
// the escape and fast-walk settings compiles to a native route that the
// shared executor already runs; a composite compiles when its segments do.
// Only verified free WarpMan confirmations can replace NPC dialogue.
func (w *World) loadScript2AssistRoutes(programs []*activities.Script) {
	byID := make(map[string]*activities.Script, len(programs))
	for _, p := range programs {
		byID[p.ID] = p
	}
	count := 0
	for _, p := range programs {
		if p.Contract == nil || p.Unavailable != "" || isSeaPass(p.ID) {
			continue
		}
		if _, reviewed := w.importedAssistRoutes[p.ID]; reviewed {
			continue
		}
		route, err := w.compileScript2Route(p, byID)
		if err != nil {
			continue
		}
		d := residentTrainingDestination{name: p.Title, level: max(1, p.Requirements().CharLevel),
			floor: route.Destination.Floor, anchor: aiWaypoint{x: route.Destination.At[0], y: route.Destination.At[1]},
			script: route, program: p, verifiedWalk: verifiedVillageWalk(p, route)}
		// Status messages use the destination name. Keep the hashed route and
		// the source script unchanged for existing checkpoints.
		var display proto.AssistScript
		describeManorWalk(d, &display)
		describeClassicWalk(d, &display)
		if display.Title != "" {
			d.name = display.Title
		}
		w.importedAssistRoutes[p.ID] = d
		count++
	}
	if count > 0 {
		w.log.Info("真人可用的导入脚本程序", "programs", count)
	}
}

// script2Code expands a composite's segments in order. A segment's own end
// returns to the composite, so only a final end remains.
func script2Code(p *activities.Script, byID map[string]*activities.Script, depth int) ([][]string, error) {
	code, _, err := expandScript2(p, byID, depth)
	return code, err
}

// Carry each source step's correction through nested run calls and end removal.
type scriptWalkOverride struct {
	point activities.Point
	tooth bool
}

func expandScript2(p *activities.Script, byID map[string]*activities.Script, depth int) ([][]string, []scriptWalkOverride, error) {
	if depth > 4 {
		return nil, nil, fmt.Errorf("组合层数过多")
	}
	var code [][]string
	var targets []scriptWalkOverride
	for pc, line := range p.Code {
		if len(line) == 0 {
			continue
		}
		if line[0] != "run" {
			code = append(code, line)
			var target activities.Point
			if pc == 7 && danaChildDetour(p) {
				target = activities.Point{19, 17}
			}
			targets = append(targets, scriptWalkOverride{point: target, tooth: toothHandoff(p, pc)})
			continue
		}
		child := byID[scriptArg(line, 1)]
		if child == nil {
			return nil, nil, fmt.Errorf("缺少片段 %s", scriptArg(line, 1))
		}
		sub, overrides, err := expandScript2(child, byID, depth+1)
		if err != nil {
			return nil, nil, err
		}
		code = append(code, sub...)
		targets = append(targets, overrides...)
	}
	if depth == 0 && p.Composite() {
		for i := len(code) - 2; i >= 0; i-- {
			if code[i][0] == "end" {
				code = slices.Delete(code, i, i+1)
				targets = slices.Delete(targets, i, i+1)
			}
		}
	}
	return code, targets, nil
}

func (w *World) assistPauseSatisfied(e *entity, c *activities.EquippedItemCheck) bool {
	if c == nil {
		return false
	}
	actual := w.residentScriptInventoryValue(e, false, c.Slots, c.Name)
	match, valid := scriptCompare(actual, c.Operator, c.Name)
	return actual != "" && match && valid
}

func routeNeedsPlayer(route *activities.NativeRoute) bool {
	return route != nil && slices.ContainsFunc(route.Steps, func(step activities.NativeRouteStep) bool { return step.Action == activities.RoutePause })
}

func (w *World) compileScript2Route(p *activities.Script, byID map[string]*activities.Script) (*activities.NativeRoute, error) {
	code, targets, err := expandScript2(p, byID, 0)
	if err != nil {
		return nil, err
	}
	req := p.Requirements()
	if req.At == nil {
		return nil, fmt.Errorf("缺少起点")
	}
	route := &activities.NativeRoute{ID: p.ID, Title: p.Title, Purpose: p.Purpose, Level: max(1, req.CharLevel),
		MinFreeBag: req.FreeBag}
	floor, at := req.At.Floor, req.At.Anchor
	ended := false
	protect := false
	for i := 0; i < len(code); i++ {
		line := code[i]
		if ended {
			return nil, fmt.Errorf("结束后还有步骤")
		}
		before := len(route.Steps)
		switch line[0] {
		case "label", "delay", "log":
		case "ifitem", "pause":
			if cross, ok := villageCrossings[p.ID]; ok && line[0] == "pause" {
				if fmt.Sprintf("%x", experienceSourceVersion(p)) != cross.source {
					return nil, fmt.Errorf("收费路线与核对版本不符")
				}
				spec := seaPasses[cross.pass]
				if floor != 40 || max(abs(at[0]-spec.gate[0]), abs(at[1]-spec.gate[1])) != 1 {
					return nil, fmt.Errorf("收费门位置不符")
				}
				route.Steps = append(route.Steps, activities.NativeRouteStep{Floor: 40, Action: activities.RouteGate, At: spec.gate, To: spec.floor, Note: "支付 300 石币通行"})
				floor, at = spec.floor, spec.dest
				break
			}
			var check *activities.EquippedItemCheck
			if line[0] == "ifitem" {
				var err error
				check, err = scriptEquipmentPrompt(code, i)
				if err != nil {
					return nil, err
				}
				i++
				line = code[i]
			}
			hint := []rune(strings.TrimSpace(scriptArg(line, 1)))
			note := "脚本已暂停，准备好后请点「继续」"
			if len(hint) > 0 {
				note = "脚本已暂停：" + string(hint[:min(120, len(hint))]) + "。准备好后请点「继续」"
			}
			route.Steps = append(route.Steps, activities.NativeRouteStep{Floor: floor, At: at, Action: activities.RoutePause, Note: note, SkipPauseIfEquipped: check})
		case "set":
			switch scriptArg(line, 1) {
			case "原地保护":
				if len(line) != 3 || (line[2] != "0" && line[2] != "1") {
					return nil, fmt.Errorf("原地保护只接受 0 或 1")
				}
				protect = line[2] == "1"
			case "自动逃跑":
				if scriptArg(line, 2) != "0" {
					route.WildBattles = activities.RouteEscapeWild
				}
			case "快速行走", "快速战斗", "走路步伐":
			default:
				return nil, fmt.Errorf("设置「%s」暂只供居民使用", scriptArg(line, 1))
			}
		case "waitmap":
			if scriptNumber(scriptArg(line, 1)) != floor {
				return nil, fmt.Errorf("地图确认和路线不一致")
			}
		case "w", "talk":
			step, arrival, used, ok := w.script2Gate(code[i:], floor, at, req.Gates)
			if to := mmFlightFloor(p.ID); to != 0 && floor == 5540 && at == (activities.Point{500, 647}) && step.To == to && step.At == (activities.Point{501, 647}) && used == 3 && w.mmFlightGate() != nil {
				// The two referral landings converge at the following walkpos.
				arrival, ok = activities.Point{15, 24}, true
			}
			if !ok && p.Composite() && len(route.Steps) > 0 && route.Steps[len(route.Steps)-1].Action == activities.RouteWalk {
				step, arrival, used, ok = w.script2ManualGate(p.ID, code[i:], floor, at)
			}
			if !ok {
				return nil, fmt.Errorf("地图 %d 对话未匹配可核验的免费通关步骤", floor)
			}
			route.Steps = append(route.Steps, step)
			floor, at = step.To, arrival
			i += used - 1
		case "walkpos", "chmap":
			point, ok := scriptPoint(line[1:])
			f := w.game.Floors[floor]
			if !ok || f == nil || !f.In(point[0], point[1]) {
				return nil, fmt.Errorf("地图 %d 坐标 %v 无法用于路线", floor, point)
			}
			step := activities.NativeRouteStep{Floor: floor, At: point, Action: activities.RouteWalk, WalkOverride: targets[i].point, ToothGuard: floor == 30007 && targets[i].tooth}
			warp, isWarp := w.game.WarpAt(floor, point[0], point[1])
			if !isWarp && (line[0] == "chmap" || !w.game.Tiles.Walkable(f, point[0], point[1])) {
				return nil, fmt.Errorf("地图 %d 坐标 %v 不是可走格或固定出口", floor, point)
			}
			if isWarp {
				next := i + 1
				for next < len(code) && (code[next][0] == "delay" || code[next][0] == "label") {
					next++
				}
				if warp.Free != "" {
					exit, _, allowed := officeExit(warp)
					if !allowed || line[0] != "chmap" {
						return nil, fmt.Errorf("地图 %d 坐标 %v 的条件入口未确认", floor, point)
					}
					warp = exit
				}
				if next == len(code) || code[next][0] != "waitmap" || scriptNumber(scriptArg(code[next], 1)) != warp.ToFloor {
					return nil, fmt.Errorf("地图 %d 坐标 %v 缺少匹配的固定出口确认", floor, point)
				}
				// The legacy dark maze repeats the exact landing as walkpos.
				// Stepping off and back onto that tile would warp backwards.
				if (p.ID == "s2-864e072cc5ae" || p.ID == "s2-864e072cc5ae-3") && floor == 30689 && point == (activities.Point{28, 11}) && point == at && line[0] == "walkpos" && warp.ToFloor == floor && warp.ToX == 19 && warp.ToY == 34 && before > 0 {
					prev := route.Steps[before-1]
					if prev.Action == activities.RouteWarp && prev.Floor == floor && prev.At == (activities.Point{19, 34}) {
						continue
					}
				}
				step.Action, step.To = activities.RouteWarp, warp.ToFloor
				floor, at = warp.ToFloor, activities.Point{warp.ToX, warp.ToY}
			} else {
				at = point
			}
			route.Steps = append(route.Steps, step)
		case "end":
			ended = true
		default:
			return nil, fmt.Errorf("含「%s」动作，暂只供居民使用", line[0])
		}
		if len(route.Steps) > before {
			route.Steps[before].ProtectPoint = protect
		}
	}
	route.ProtectDestination = protect
	if len(route.Steps) == 0 {
		return nil, fmt.Errorf("路线没有步骤")
	}
	route.Destination = activities.RouteDestination{Floor: floor, At: at}
	// A terminal manual handoff never implies stationary training.
	if route.Steps[len(route.Steps)-1].Action == activities.RoutePause || sceneryEndLevel(p) != 0 {
		ended = true
	}
	if p.Goal != nil {
		// A goal segment trains or captures at the route's end until its
		// condition holds, whatever the last part's own end says.
		ended = false
	}
	if !ended && w.game.Battle != nil {
		// A program that stops at a spot without ending leaves the fighting
		// to the helper: run it as training at that encounter area.
		if area := w.game.Battle.AreaAt(floor, at[0], at[1]); area != nil && area.ProbMax > 0 {
			route.Destination.Encounter = area.Index
		}
	}
	return route, nil
}

// describeScript2Entry adds the contract check to a panel entry: what is
// missing is listed before the player can start it.
func (w *World) describeScript2Entry(e *entity, d residentTrainingDestination, entry *proto.AssistScript) {
	p := d.program
	entry.Category = p.Category
	if doctorWalk(p.ID) {
		if id, hint := w.doctorJourney(e); id != p.ID {
			entry.Reason = hint
			entry.StartAnyway = false
		}
	}
	describeManorWalk(d, entry)
	describeClassicWalk(d, entry)
	if hint := w.abuHint(e, p.ID); hint != "" {
		entry.Purpose += " " + hint
	}
	if wellWalk(p.ID) {
		entry.Purpose += " " + w.wellHint(e)
	}
	w.describeGaruna(e, entry)
	w.describeRex(e, entry)
	if hint := w.mmFlightBlock(e, p.ID); hint != "" {
		entry.Reason = hint
	}
	w.describeAntelope(e, entry)
	w.describeShinzo(e, entry)
	describeSealWalk(e, entry)
	w.describeSealArmour(e, entry)
	w.describeSky(e, entry)
	w.describeSig(e, entry)
	// Later zoo stages no longer use the original three-part gate contract.
	if sigGateRoute(p.ID) && w.sigGatePast(e) {
		if entry.Reason != "" {
			entry.Reason = "当前为后续剧情，请按进度提示操作"
		}
		entry.Maps = nil
		return
	}
	if warning := w.skyRingWarning(e, p.ID); warning != "" && entry.Reason == "" && e.aiActor == nil {
		entry.Reason, entry.StartAnyway = warning, true
	}
	if hint := w.sceneryInstruction(e, d); hint != "" {
		if title := sceneryTitle(p); title != p.Title {
			// Keep the original program title for saved plans and exact-name lookup.
			entry.Title = title
			entry.Purpose = fmt.Sprintf("仅带路，到%s（地图 %d）后停止。", w.floorName(d.floor), d.floor)
		}
		if sceneryLevel(p.ID) != 0 {
			entry.Folder = "玛蕾菲雅 › 带MM看风景脚本"
		}
		// The imported generic note asks for three slots even on levels 30 and 75.
		entry.Purpose = strings.Replace(entry.Purpose, "请手动确认看风景进度，留三个道具空位。", "", 1)
		entry.Purpose = strings.Replace(entry.Purpose, "请先过守门人，到站自行与 MM 对话。", "请先过守门人。", 1)
		entry.Purpose += " " + hint
	}
	if p.ID == officeWalkID {
		entry.Purpose = "单人带伐木命令书到林务局，脚本在局长面前停止。战胜后可用任务辅助换悔过书并回渔村交付。"
		if gap := w.officeReturnGap(e); gap != "" {
			entry.Purpose += gap
		} else {
			entry.Purpose += "已备渔村羽毛，返程用票前会请你确认。"
		}
	}
	w.describeScriptContract(e, p, entry)
	if hunt, ok := mmHunts[p.ID]; ok && (!hunt.ready(w, e) || w.freeBagSlots(e) < 2 || hunt.keeper(w) == nil) {
		entry.Reason = p.Purpose
		entry.StartAnyway = false
		return
	}
	if !w.sotDWalkStart(e, p.ID) {
		entry.Reason = sotDStoneHint
		entry.StartAnyway = false
		return
	}
	if gate, ok := script2Handoffs[p.ID]; ok {
		entry.Purpose += fmt.Sprintf(" 到%s处需亲自对话，过关后点「继续」。", gate.name)
	}
	if missing := w.contractShortfalls(e, playerScriptRequirements(e, p)); len(missing) > 0 && entry.Reason == "" {
		entry.Reason = "缺少条件：" + describeShortfalls(missing)
		if p.Category == "素材" && p.Contract != nil && len(p.Contract.Requires.Gates) > 0 && slices.Contains(p.Contract.Requires.Events, 4) && !e.eventDone(4) {
			entry.Reason = "此路线要求先完成成人礼"
		}
	}
	if p.Composite() {
		entry.Steps = append([]string{fmt.Sprintf("由 %d 个片段组成：%s", len(p.Segments), w.script2SegmentTitles(p))}, entry.Steps...)
	}
}

func (w *World) script2SegmentTitles(p *activities.Script) string {
	titles := ""
	for i, id := range p.Segments {
		if i > 0 {
			titles += " → "
		}
		if seg := w.aiActorsScript(id); seg != nil {
			titles += seg.Title
		} else {
			titles += id
		}
	}
	return titles
}

func (w *World) aiActorsScript(id string) *activities.Script {
	for _, p := range w.assistPrograms {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// script2StartBlock is the start-time contract check of the shared executor:
// it refuses to start while something is missing and names all of it. A
// player who chose to start anyway is refused only for a fatal shortfall
// (nonFatalShortfall); the run pauses later if the rest is really needed.
func (w *World) script2StartBlock(e *entity, d residentTrainingDestination, anyway bool) (assistTaskReason, string) {
	if d.program != nil {
		if hint := w.mmDoorBlock(e, d.program.ID); hint != "" {
			return assistReasonUnavailable, hint
		}
	}
	if d.program != nil && doctorWalk(d.program.ID) {
		if id, hint := w.doctorJourney(e); e.aiActor != nil || id != d.program.ID {
			return assistReasonUnavailable, hint
		}
	}
	if d.program != nil {
		if s, ok := mmHunts[d.program.ID]; ok && (!s.ready(w, e) || w.freeBagSlots(e) < 2 || s.keeper(w) == nil) {
			return assistReasonUnavailable, d.program.Purpose
		}
	}
	if d.program != nil && mmPracticeWalk(d.program.ID) {
		if e.aiActor != nil {
			if _, leg := w.residentMarefiaLeg(e); leg != d.program.ID {
				return assistReasonUnavailable, "居民根据战力和补给自行选择练宠地点。"
			}
		}
		if id, hint := w.mmJourneyChoice(e, false); id != d.program.ID {
			// The fourth floor is an earlier stop on the seventh floor
			// journey, never the reverse. Residents also need the exact
			// independent practice offer above. Players can select it
			// explicitly on the common part of the road.
			if !w.mmFourthPrefix(e, d, id) {
				return assistReasonUnavailable, hint
			}
		}
	}
	if d.program != nil {
		if hint := w.mmFlightBlock(e, d.program.ID); hint != "" {
			return assistReasonUnavailable, hint
		}
	}
	if d.program != nil && (!anyway || e.aiActor != nil) {
		if warning := w.skyRingWarning(e, d.program.ID); warning != "" {
			return assistReasonConfirmation, warning
		}
	}
	if d.program != nil && !w.sotDWalkAllowed(e, d.program.ID) {
		return assistReasonUnavailable, sotDStoneHint
	}
	if d.program != nil && d.program.ID == sotDMine && !w.sotMineReady(e) {
		return assistReasonUnavailable, "请单人核对矿工免费入口"
	}
	if d.program != nil && kinzoWrongBank(e, d.program.ID) {
		return assistReasonPath, kinzoStart
	}
	if d.program == nil || anyway && w.playerRouteLevelAdvice(e, d) {
		return "", ""
	}
	missing := w.contractShortfalls(e, playerScriptRequirements(e, d.program))
	if anyway && e.aiActor == nil {
		missing = slices.DeleteFunc(missing, func(s scriptShortfall) bool {
			if s.Kind == shortfallBag || s.Kind == shortfallPetSlot {
				return playerSpaceAdvice(e, d)
			}
			return nonFatalShortfall(s.Kind)
		})
	}
	if len(missing) == 0 {
		return "", ""
	}
	return missing[0].Reason, "缺少条件：" + describeShortfalls(missing)
}

// The legacy detour steps onto the child NPC and immediately doubles back.
// Keep both program and route offsets stable for existing checkpoints.
func danaChildDetour(p *activities.Script) bool {
	if p == nil {
		return false
	}
	switch p.ID {
	case "s2-71b59fd52761", "s2-d0b41a569350", "s2-0c128f0efba2-1", "s2-dab87e14ee2a-1":
	default:
		return false
	}
	prefix := [][]string{
		{"waitmap", "5106", "3"}, {"walkpos", "19", "36"}, {"walkpos", "19", "32"}, {"set", "自动逃跑", "1"},
		{"walkpos", "19", "26"}, {"walkpos", "19", "21"}, {"walkpos", "19", "17"}, {"walkpos", "18", "17"},
		{"walkpos", "19", "24"}, {"walkpos", "19", "32"}, {"walkpos", "18", "40"}, {"walkpos", "16", "48"},
		{"chmap", "16", "49"}, {"waitmap", "5100", "3"},
	}
	return len(p.Code) >= len(prefix) && slices.EqualFunc(p.Code[:len(prefix)], prefix, slices.Equal[[]string])
}

func scriptEquipmentPrompt(code [][]string, i int) (*activities.EquippedItemCheck, error) {
	line := code[i]
	// This form branches over exactly one player prompt. It can
	// never skip a movement, NPC action or payment.
	if i+2 >= len(code) || len(line) != 5 || line[0] != "ifitem" || line[3] == "" || line[4] == "" ||
		scriptArg(code[i+1], 0) != "pause" || len(code[i+2]) != 2 || code[i+2][0] != "label" || code[i+2][1] != line[4] {
		return nil, fmt.Errorf("暂不支持该物品分支")
	}
	lo, hi, ok := scriptSlotRange(line[1])
	empty, valid := scriptCompare("", line[2], line[3])
	if !ok || lo < 101 || hi >= 101+data.EquipSlots || (line[2] != "=" && line[2] != "LIKE") || !valid || empty {
		return nil, fmt.Errorf("需要有效的装备栏与物品条件")
	}
	return &activities.EquippedItemCheck{Slots: line[1], Operator: line[2], Name: line[3]}, nil
}
