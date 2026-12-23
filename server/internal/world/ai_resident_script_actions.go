package world

import (
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func scriptPoint(args []string) (activities.Point, bool) {
	x, ex := strconv.Atoi(scriptArg(args, 0))
	y, ey := strconv.Atoi(scriptArg(args, 1))
	return activities.Point{x, y}, ex == nil && ey == nil && x >= 0 && y >= 0
}

func (run *residentScriptRun) walkTarget(floor int, op string, a []string) (activities.Point, bool) {
	point, ok := scriptPoint(a)
	if floor == 60055 && op == "walkpos" && point == (activities.Point{25, 49}) {
		if detour, use := goldCaveWaypoint(run.script.ID, run.script.Code, run.pc); use {
			point = detour
		}
	}
	if run.pc == 7 && floor == 5106 && op == "walkpos" && point == (activities.Point{18, 17}) && danaChildDetour(run.script) {
		point = activities.Point{19, 17}
	}
	return point, ok
}

func (run *residentScriptRun) confirmedExitFloor() int {
	var destination int
	for _, line := range run.script.Code[run.pc+1 : min(run.pc+10, len(run.script.Code))] {
		if len(line) == 0 || line[0] == "delay" {
			continue
		}
		switch line[0] {
		case "waitmap":
			destination = scriptNumber(scriptArg(line, 1))
		case "wait":
			if scriptArg(line, 1) == "地图" {
				destination = scriptNumber(scriptArg(line, 2))
			}
		}
		break
	}
	return destination
}

func (w *World) walkResidentScript(e *entity, run *residentScriptRun, op string, a []string) bool {
	if e.floor == 300 && op == "walkpos" && mmDoorMarker(run.script, run.pc) {
		if !w.passMMDoor(e) {
			w.finishResidentScript(e, mmDoorAdvice, false)
			return true
		}
		run.advance()
		run.acted = true
		return true
	}
	point, ok := run.walkTarget(e.floor, op, a)
	floor := w.game.Floors[e.floor]
	if !ok || floor == nil || !floor.In(point[0], point[1]) {
		// Old scripts start in the village after returning to the record point; this server can land inside the elder's house.
		r := e.aiActor.resident
		village := w.game.Floors[r.circuit.villageFloor]
		if op == "walkpos" && ok && run.returnedHome && e.floor == r.circuit.homeFloor &&
			run.entryFloor == r.circuit.villageFloor && village != nil && village.In(point[0], point[1]) {
			w.walkAIResident(e, r.circuit.leaveHome[r.doorOffset])
			if e.aiActor.nextStep.After(w.now()) && !e.aiActor.nextStep.Equal(e.aiActor.pacedStep) {
				w.retryResidentScript(e, "返回记录点后找不到通往村里的出口", "")
			}
			return true
		}
		w.retryResidentScript(e, "目标坐标不在当前地图上", "")
		return true
	}
	goal := aiWaypoint{x: point[0], y: point[1]}
	var landing activities.Point
	if warp, ok := w.game.WarpAt(e.floor, goal.x, goal.y); ok {
		destination := run.confirmedExitFloor()
		if warp.Free != "" {
			goal.office = op == "chmap"
			var allowed bool
			warp, allowed = w.scriptExit(e, warp, destination)
			if !goal.office || !allowed {
				w.retryResidentScript(e, "条件入口未确认，请核对单人状态、任务进度和所需道具", "")
				return true
			}
		}
		if reason := w.warpClosedReason(warp); reason != "" {
			run.retry, run.retryReason = w.now().Add(15*time.Second), reason
			return true
		}
		if destination != warp.ToFloor {
			w.retryResidentScript(e, "入口没有与本服原生传送一致的下一层确认", "")
			return true
		}
		goal.exitFloor = warp.ToFloor
		landing = activities.Point{warp.ToX, warp.ToY}
	} else if op == "chmap" {
		w.retryResidentScript(e, "指定位置没有原生地图入口", "")
		return true
	}
	if goal.exitFloor == 0 && goal.reached(e.x, e.y) {
		if q := run.help; q != nil && q.choice == "walking" {
			// External movement or a cursor change cannot earn model credit.
			if run.residentScriptFrame == run.retryFrame && q.plan.Map == e.floor &&
				q.plan.Checkpoint.Target == point && q.from == (assistRoutePoint{e.floor, e.x, e.y}) {
				q.recordAdvance()
				run.help = nil
			} else {
				run.handBackInterpreterHelp()
			}
		}
		run.lastPoint, run.lastFloor = point, e.floor
		run.advance()
		return false
	}
	// Pathfinding treats a visible player as an obstacle. Wait for the
	// actual tile to clear, never advance the cursor or bypass a portal.
	if goal.exitFloor == 0 && run.help == nil && w.residentDeadlineRoute(run.script) && w.playerOnScriptTarget(e.floor, point) {
		now := w.now()
		if run.occupiedSince.IsZero() {
			run.occupiedSince = now
		}
		if now.Sub(run.occupiedSince) >= 30*time.Second {
			run.occupiedPaused = true
			if run.casualtyCost == 0 && w.suspendExpiredTransport(e, run) {
				return true
			}
			w.finishResidentScript(e, "途经点仍有玩家停留，稍后再走", false)
			return true
		}
		run.retry, run.retryReason = now.Add(2*time.Second), "等待玩家离开目标格"
		run.stagnant = 0
		return true
	}
	run.occupiedSince = time.Time{}
	run.returnedHome = false
	before, x, y := e.floor, e.x, e.y
	p := e.aiActor
	advanceExit := func() {
		if q := run.help; q != nil && q.choice == "walking" {
			if q.plan.Checkpoint.TargetFloor != 0 && q.plan.landing == (assistRoutePoint{e.floor, e.x, e.y}) {
				q.recordAdvance()
				run.help = nil
			} else {
				w.finishResidentScript(e, "入口实际落点变化，请重新核对路线", false)
				return
			}
		}
		run.lastFloor = 0
		run.stagnant = 0
		run.advance()
	}
	w.walkAIResidentWithWarp(e, goal, advanceExit)
	if before != e.floor {
		return true
	}
	if goal.exitFloor == before && (e.x != x || e.y != y) &&
		max(abs(x-goal.x), abs(y-goal.y)) == 1 && (activities.Point{e.x, e.y} == landing) {
		advanceExit()
		return true
	}
	if e.x != x || e.y != y {
		if q := run.help; q != nil && q.choice == "walking" {
			q.from = assistRoutePoint{e.floor, e.x, e.y}
		}
		run.stagnant = 0
		run.acted = true
		// Keep the final move on this loop while verifying a helped step.
		if run.help == nil {
			w.queueResidentRouteWalk(e, run, goal)
		}
		return true
	}
	if p.nextStep.After(w.now()) && !p.nextStep.Equal(p.pacedStep) {
		if goal.exitFloor != 0 && run.help == nil {
			step := activities.Step{Target: activities.Route{Floor: before, At: point, To: goal.exitFloor, Action: "walk"}}
			if w.tryResidentAlternateEntrance(e, step, advanceExit) {
				p.nextStep = p.pacedStep
				return true
			}
		}
		w.retryResidentScript(e, "原生寻路无法到达坐标", "")
	}
	return true
}

func (w *World) waitResidentScript(e *entity, run *residentScriptRun, op string, args []string) bool {
	if op == "wait" {
		name := scriptArg(args, 0)
		args = args[min(len(args), 1):]
		op = map[string]string{"地图": "waitmap", "座标": "waitpos", "坐标": "waitpos", "对话": "waitdlg", "道具": "waititem", "宠物": "waitpet"}[name]
	}
	now := w.now()
	var ready, valid bool
	var timeIndex int
	switch op {
	case "waitmap":
		floor, err := strconv.Atoi(scriptArg(args, 0))
		valid = err == nil && w.game.Floors[floor] != nil
		ready, timeIndex = floor == e.floor, 1
	case "waitpos":
		point, ok := scriptPoint(args)
		valid, ready, timeIndex = ok, (activities.Point{e.x, e.y} == point), 2
	case "waitdlg":
		text, line := scriptArg(args, 0), scriptArg(args, 1)
		if _, err := strconv.Atoi(text); err == nil {
			line, text = text, line
		}
		valid, ready, timeIndex = len(args) >= 2, scriptDialogMatches(e.window, text, line), 2
	case "waititem", "waitpet":
		subject, value := scriptArg(args, 0), scriptArg(args, 1)
		actual := w.residentScriptInventoryValue(e, op == "waitpet", subject, value)
		valid, ready, timeIndex = subject != "" && value != "", actual == value, 2
	}
	if ready && valid {
		run.advance()
		return false
	}
	if !valid {
		w.retryResidentScript(e, "等待条件或地图没有原生对应项", "")
		return true
	}
	if run.returnedHome {
		circuit := e.aiActor.resident.circuit
		if op == "waitmap" && e.floor == circuit.homeFloor && scriptNumber(args[0]) == circuit.villageFloor {
			p := e.aiActor
			w.walkAIResident(e, circuit.leaveHome[e.aiActor.resident.doorOffset])
			if p.nextStep.After(now) && !p.nextStep.Equal(p.pacedStep) {
				w.retryResidentScript(e, "返回记录点后找不到通往村里的出口", "")
			}
			return true
		}
		if op == "waitpos" && e.floor == circuit.villageFloor {
			at, _ := scriptPoint(args)
			if max(abs(e.x-at[0]), abs(e.y-at[1])) <= 20 {
				run.returnedHome = false // Allow ordinary movement to verify the old approach point.
				if !w.walkResidentScript(e, run, "walkpos", args) {
					return false
				}
				run.returnedHome = true
				return true
			}
		}
	}
	timeout, branch := 3, scriptArg(args, timeIndex)
	if seconds, err := strconv.Atoi(branch); err == nil && seconds > 0 && !strings.HasPrefix(branch, "+") {
		timeout, branch = min(seconds, 15), scriptArg(args, timeIndex+1)
	}
	if run.waitPC != run.pc {
		run.waitPC, run.waitUntil = run.pc, now.Add(time.Duration(timeout)*time.Second)
	}
	run.stagnant = 0
	if !now.Before(run.waitUntil) {
		reason := "等待 " + op + " 超时"
		if op == "waitdlg" {
			reason = run.lastNPC.describe("NPC 回应与脚本预期不符")
		}
		w.retryResidentScript(e, reason, branch)
	} else if run.walk || run.fast {
		w.residentScriptPatrol(e, run)
	}
	return true
}

func (w *World) runResidentNPCAction(e *entity, run *residentScriptRun, failure string, action, advance func() bool, fail func(string) bool) bool {
	result := e.captureResidentNPC()
	defer func() { e.residentNPC = nil }()
	previous := e.window
	ok := action()
	if !ok || result.refused != "" {
		if result.text == "" && previous != nil {
			e.rememberResidentNPC(w.floors[e.floor][previous.npc], previous.text)
		}
		run.lastNPC = *result
		return fail(result.describe(failure))
	}
	run.lastNPC = *result
	return advance()
}

func scriptDialogMatches(win *npcWindow, text, line string) bool {
	if win == nil {
		return false
	}
	if text == "?" {
		return true
	}
	s := win.text
	if n := scriptNumber(line); n > 0 {
		lines := strings.Split(s, "\n")
		if n > len(lines) {
			return false
		}
		s = lines[n-1]
	}
	if strings.ContainsAny(text, "*?") {
		ok, _ := scriptCompare(strings.TrimSpace(s), "LIKE", text)
		return ok
	}
	return text != "" && strings.Contains(s, text)
}

func (w *World) residentScriptTalk(e *entity, op string, args []string) bool {
	if op == "w" {
		if at, ok := scriptPoint(args); ok && at != (activities.Point{}) && at != (activities.Point{e.x, e.y}) {
			return false
		}
	}
	direction := strings.ToUpper(scriptArg(args, 2))
	if len(direction) == 1 && direction[0] >= 'A' && direction[0] <= 'H' {
		direction = [...]string{"北", "东北", "东", "东南", "南", "西南", "西", "西北"}[direction[0]-'A']
	}
	if offset, ok := map[string][2]int{"北": {0, -1}, "东北": {1, -1}, "东": {1, 0}, "东南": {1, 1},
		"南": {0, 1}, "西南": {-1, 1}, "西": {-1, 0}, "西北": {-1, -1}}[direction]; ok {
		args = []string{strconv.Itoa(e.x + offset[0]), strconv.Itoa(e.y + offset[1])}
	} else if op == "w" {
		args = nil
	}
	explicit, hasPoint := scriptPoint(args)
	hasPoint = hasPoint && explicit != (activities.Point{})
	var target *entity
	for _, n := range w.floors[e.floor] {
		if n.npc == nil || n.hidden() {
			continue
		}
		if hasPoint && explicit != (activities.Point{n.x, n.y}) {
			continue
		}
		if chebyshev(e, n) > 1 && !(op == "talk" && hasPoint && ordinaryAIShop(n) && residentCounter(n).reached(e.x, e.y)) {
			continue
		}
		if target != nil {
			return false
		}
		target = n
	}
	if target == nil {
		return false
	}
	e.window = nil
	w.talkNPC(e, target)
	return true
}

func (w *World) residentScriptKeyword(e *entity, word string) bool {
	if word == "" {
		return false
	}
	for _, n := range w.floors[e.floor] {
		if n.npc == nil || n.hidden() || n.npc.Function != "ExChangeMan" || chebyshev(e, n) > 1 {
			continue
		}
		for _, segment := range strings.Split(n.npc.Arg, "EventEnd") {
			if key, ok := data.ArgField(segment, "KeyWord"); ok && key == word {
				w.face(e, n)
				w.exchangeTalk(e, n, word)
				return true
			}
		}
	}
	return false
}

// scriptWindowButton names a window button. Imported helper scripts also
// name the buttons of a two-button window by position: OK or YES on the left,
// CANCEL or NO on the right.
func scriptWindowButton(label string, buttons int) int {
	switch label {
	case "左键":
		if buttons&BtnYes != 0 {
			return BtnYes
		}
		return BtnOK
	case "右键":
		if buttons&BtnNo != 0 {
			return BtnNo
		}
		return BtnCancel
	}
	return map[string]int{"OK": BtnOK, "确定": BtnOK, "确定键": BtnOK, "是": BtnYes, "否": BtnNo, "CANCEL": BtnCancel,
		"取消": BtnCancel, "下一页": BtnNext, "继续": BtnNext}[strings.ToUpper(label)]
}

func (w *World) residentScriptButton(e *entity, label string) bool {
	win := e.window
	if win == nil || win.npc == 0 || win.aiOffer != nil || win.aiRequest != nil {
		return false
	}
	n := w.floors[e.floor][win.npc]
	if n == nil || n.npc == nil || n.hidden() || chebyshev(e, n) > 5 {
		return false
	}
	if win.kind == "shop" && win.seq == seqShopStart {
		if n.npc.Function != "ItemShop" || chebyshev(e, n) > 2 || (label != "1" && label != "2" && label != "3") {
			return false
		}
		w.npcWindowReply(e.id, win.npc, win.seq, 0, label)
		return true
	}
	button := scriptWindowButton(label, win.buttons)
	if win.kind == "select" {
		i := scriptNumber(label)
		rows := strings.Split(win.text, "\n")
		if i <= 0 || i > len(rows) || strings.TrimSpace(rows[i-1]) == "" {
			return false
		}
		w.npcWindowReply(e.id, win.npc, win.seq, 0, strconv.Itoa(i))
		return true
	}
	if button == 0 || win.buttons&button == 0 {
		return false
	}
	w.npcWindowReply(e.id, win.npc, win.seq, button, "")
	return true
}

func (w *World) residentScriptUseItem(e *entity, args []string) bool {
	slot, item := w.residentScriptNamedItem(e, scriptArg(args, 0))
	if item == nil {
		return false
	}
	def := w.itemDef(item)
	if def == nil || def.Field == 1 {
		return false
	}
	target := scriptNumber(scriptArg(args, 1))
	var pet *Pet
	if target != 0 {
		if target < 1 || target > len(e.pets.Pets) || e.pets.Pets[target-1] == nil {
			return false
		}
		pet = e.pets.Pets[target-1]
	}
	before, uses, charges := item.count(), item.Used, item.Uses
	positions := [3]int{e.floor, e.x, e.y}
	switch def.UseFunc {
	case "ITEM_useRecovery":
		w.useRecoveryField(e, e, slot, def, pet)
	case "ITEM_useWarp":
		if pet != nil {
			return false
		}
		w.useWarp(e, slot, def)
	case "ITEM_useWarpForNum":
		if pet != nil {
			return false
		}
		w.useWarpForNum(e, slot, def)
	case "ITEM_useEncounter", "ITEM_useDeathcounter", "ITEM_useNoenemy":
		if pet != nil {
			return false
		}
		w.useItem2(e, slot, def, nil)
	default:
		return false
	}
	return e.inv[slot] != item || item.count() != before || item.Used != uses || item.Uses != charges || [3]int{e.floor, e.x, e.y} != positions
}

func (w *World) residentScriptNamedItem(e *entity, name string) (int, *Item) {
	if index := scriptNumber(name); index > 0 && data.EquipSlots+index-1 < data.ItemSlots {
		slot := data.EquipSlots + index - 1
		return slot, e.inv[slot]
	}
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if item := e.inv[i]; item != nil && scriptItemMatches(w.itemDef(item), w.itemName(item), name) {
			return i, item
		}
	}
	return 0, nil
}

// residentScriptPetMail sends `petmail 宠物 道具 名片`: the pet counts from 1
// and an explicit 0 picks the first pet that is neither fighting nor ridden,
// the item is optional and the card counts from 1. A pet argument that is
// missing, not a number or outside 0..PetSlots is rejected rather than read as
// "any pet". It returns why the step or the native pet mail refused, "" when
// sent.
func (w *World) residentScriptPetMail(e *entity, args []string) string {
	pet, err := strconv.Atoi(scriptArg(args, 0))
	if err != nil || pet < 0 || pet > PetSlots {
		return "宠物邮件的宠物参数无效（应为 0 或 1–" + strconv.Itoa(PetSlots) + "）"
	}
	card := scriptNumber(scriptArg(args, 2)) - 1
	if card < 0 || card >= addressMax || e.book[card] == nil {
		return "名片匣里没有指定的邮寄对象"
	}
	petSlot := pet - 1
	if pet == 0 {
		for i, p := range e.pets.Pets {
			if p != nil && !p.Away && i != e.pets.Battle && i != e.pets.Ride && p.LimitLevel == 0 && !p.Guard &&
				!strings.HasPrefix(p.Name, "*") {
				petSlot = i
				break
			}
		}
		if petSlot < 0 {
			return "没有可以邮寄的闲置宠物"
		}
	}
	itemSlot := -1
	if name := scriptArg(args, 1); name != "" {
		slot, item := w.residentScriptNamedItem(e, name)
		if item == nil {
			return "身上没有要寄的道具"
		}
		itemSlot = slot
	}
	reason, _, valid := w.petMailBlock(e, card, petSlot, itemSlot)
	switch {
	case !valid:
		return "宠物或道具不能用宠物邮件寄送"
	case reason != "":
		return reason
	}
	w.sendPetMail(e, petSlot, itemSlot, e.book[card], "")
	return ""
}

// scriptSlotItem reads a helper item location: bag slots count from 1 and
// equipment slots from 101 (head, body, arm, two accessories, ...).
func scriptSlotItem(e *entity, n int) (*Item, bool) {
	switch {
	case n >= 1 && data.EquipSlots+n-1 < data.ItemSlots:
		return e.inv[data.EquipSlots+n-1], true
	case n >= 101 && n-101 < data.EquipSlots:
		return e.inv[n-101], true
	}
	return nil, false
}

// scriptSlotRange parses `a-b` over bag or equipment slots.
func scriptSlotRange(s string) (int, int, bool) {
	lo, hi, ok := strings.Cut(s, "-")
	a, ea := strconv.Atoi(lo)
	b, eb := strconv.Atoi(hi)
	return a, b, ok && ea == nil && eb == nil && a <= b && b-a < data.ItemSlots
}

func scriptItemMatches(def *data.ItemDef, name, wanted string) bool {
	if strings.ContainsAny(wanted, "*?") {
		ok, err := path.Match(wanted, name)
		return ok && err == nil
	}
	if floor, ok := strings.CutPrefix(wanted, "feather:"); ok {
		if !residentTravelFeather(def) || def.UseFunc != "ITEM_useWarp" {
			return false
		}
		args := strings.Fields(def.Argument)
		return len(args) >= 4 && args[1] == floor
	}
	return name == wanted
}

func (w *World) residentScriptTripReady(e *entity, script *activities.Script) bool {
	if w.mmDoorBlock(e, script.ID) != "" {
		return false
	}
	if heroMountSource(script.ID) != "" {
		return w.heroMountDeparture(e, script)
	}
	if fordMountSource(script.ID) != "" {
		return e.floor == fishingVillage && w.fordMountDeparture(e, script)
	}
	if isSeaPass(script.ID) {
		d := w.importedAssistRoutes[script.ID]
		return d.program == script && e.floor == script.Floor && e.party == nil && w.canPaySeaPass(e, script.ID)
	}
	if d, ok := w.importedAssistRoutes[script.ID]; ok && d.craft != nil && d.craft.remote != nil {
		quote, reason := w.playerCraftQuote(e, d)
		return reason == "" && quote <= w.residentDiscretionaryGold(e)
	}
	// Required and start items are part of the program's requirements
	// (scriptShortfalls), which a resident prepares before it starts.
	if species := residentDepositSpecies(script); species != "" {
		return w.residentDepositSlot(e, species) >= 0
	}
	if script.StartFeather == 0 {
		return true
	}
	feather, _ := w.residentScriptFeatherQuote(e, script.StartFeather)
	return feather != nil
}

func (w *World) residentScriptFeatherQuote(e *entity, destination int) (*data.ItemDef, int) {
	wanted := "feather:" + strconv.Itoa(destination)
	if _, item := w.residentScriptNamedItem(e, wanted); item != nil {
		return w.itemDef(item), 0
	}
	offer := w.residentFeatherOffer(e, e.floor, wanted, w.residentDiscretionaryGold(e))
	return offer.good.def, offer.good.price
}

func (w *World) residentFeatherOffer(e *entity, floor int, wanted string, budget int) residentSupplyPurchase {
	return w.featherOffer(e, floor, wanted, budget, nil)
}

func (w *World) featherOffer(e *entity, floor int, wanted string, budget int, accepts func(shopGood) bool) residentSupplyPurchase {
	var best residentSupplyPurchase
	for _, n := range w.floors[floor] {
		if n.npc == nil || !ordinaryAIShop(n) || n.hidden() {
			continue
		}
		for _, good := range w.npcShopGoods(n) {
			if good.price < 0 || good.price > budget || good.fame > e.char.Fame ||
				!scriptItemMatches(good.def, good.def.Name, wanted) || accepts != nil && !accepts(good) {
				continue
			}
			if best.shop == nil || good.price < best.good.price ||
				good.price == best.good.price && (good.def.ID < best.good.def.ID ||
					good.def.ID == best.good.def.ID && n.id < best.shop.id) {
				best = residentSupplyPurchase{n, good, 1}
			}
		}
	}
	return best
}

// Automatic recovery accepts the switch followed by optional HP, pet HP, MP,
// medicine and spirit settings. After pause and resume, an optional ride HP
// overrides the shared pet threshold, including 0 to disable routine mount care.
func basicResidentFieldRecovery() fieldRecovery {
	return fieldRecovery{healHP: 65, petHP: 70, mp: 25, medicine: true, spirits: true}
}

func hasSTWRecoveryOptions(args []string) bool {
	return len(args) >= 3 && strings.HasPrefix(args[len(args)-2], "stwField=")
}

// An enabled policy.set 自动恢复 may end with stwField=1 stwMP=30.
// Both fields are required together so a legacy MP percentage or pair of
// encounter thresholds can never be interpreted as an absolute MP level.
func residentScriptRecovery(args []string) (fieldRecovery, bool) {
	n := len(args)
	if !hasSTWRecoveryOptions(args) {
		return residentBaseRecovery(args)
	}
	mode := strings.TrimPrefix(args[n-2], "stwField=")
	points, ok := strings.CutPrefix(args[n-1], "stwMP=")
	mp, err := strconv.Atoi(points)
	if args[0] != "1" || (mode != "0" && mode != "1") || !ok || err != nil ||
		mp < 0 || mp > 100 || strconv.Itoa(mp) != points {
		return fieldRecovery{}, false
	}
	recovery, ok := residentBaseRecovery(args[:n-2])
	if !ok {
		return fieldRecovery{}, false
	}
	recovery.stwField, recovery.stwMP = mode == "1", mp
	return recovery, true
}

func residentBaseRecovery(args []string) (fieldRecovery, bool) {
	switch scriptArg(args, 0) {
	case "0":
		return fieldRecovery{}, len(args) == 1
	case "1":
		if len(args) == 1 {
			return basicResidentFieldRecovery(), true
		}
	default:
		return fieldRecovery{}, false
	}
	if (len(args) != 6 && len(args) != 8 && len(args) != 9) || args[4] != "0" && args[4] != "1" || args[5] != "0" && args[5] != "1" {
		return fieldRecovery{}, false
	}
	var thresholds [3]int
	for i, arg := range args[1:4] {
		value, err := strconv.Atoi(arg)
		if err != nil || value < 0 || value > 95 {
			return fieldRecovery{}, false
		}
		thresholds[i] = value
	}
	recovery := fieldRecovery{healHP: thresholds[0], petHP: thresholds[1], mp: thresholds[2],
		medicine: args[4] == "1", spirits: args[5] == "1"}
	if len(args) >= 8 {
		pause, pauseErr := strconv.Atoi(args[6])
		resume, resumeErr := strconv.Atoi(args[7])
		if pauseErr != nil || resumeErr != nil || pause < 0 || pause > 99 ||
			(pause != 0 && (resume <= pause || resume > 100)) || pause == 0 && resume != 0 {
			return fieldRecovery{}, false
		}
		recovery.setEncounterThresholds(pause, resume)
	}
	if len(args) == 9 {
		rideHP, err := strconv.Atoi(args[8])
		if err != nil || rideHP < 0 || rideHP > 95 {
			return fieldRecovery{}, false
		}
		recovery.separateRideHP, recovery.rideHP = true, rideHP
	}
	return recovery, true
}

func (run *residentScriptRun) releaseTemporaryRecovery() {
	if run.temporaryRecovery {
		run.stwTrial = nil
		run.recovery, run.temporaryRecovery = nil, false
		run.encounterRecovery = encounterRecoveryState{}
		run.encounterPausedAt = time.Time{}
	}
}

func (w *World) residentScriptSetting(e *entity, run *residentScriptRun, args []string) bool {
	on := scriptArg(args, 1) != "0"
	switch scriptArg(args, 0) {
	case "原地保护":
		run.protect = on
	case "走动遇敌":
		run.walk = on
	case "快速遇敌":
		run.fast, run.stationaryWithoutItem = on, false
	case "原地遇敌":
		if value := scriptArg(args, 1); value != "0" && value != "1" {
			return true
		}
		run.fast, run.stationaryWithoutItem = on, on
		if on {
			e.stay = false
			run.assistNext = time.Time{}
		}
	case "自动捉宠":
		if on && !run.catch {
			e.aiActor.resident.nextCapture = time.Time{}
		}
		run.catch = on
	case "自动逃跑":
		run.escapeEncounters = on
	case "减少野怪":
		switch scriptArg(args, 1) {
		case "0":
			run.regularEncounters = true
		case "1":
			run.regularEncounters = false
		default:
			return true
		}
		return false
	case "吃鱼鳃草":
		run.suppressWaterBreath = !on
		if on {
			w.useWaterBreathAssist(e)
		}
		return false
	case "自动恢复", "自动补血":
		var tune stwRole
		if len(args) >= 4 && strings.HasPrefix(args[len(args)-2], "stwMP=") {
			switch args[len(args)-1] {
			case "stwTune=1":
				tune = stwOwner
			case "stwTune=pet":
				tune = stwBattlePet
			case "stwTune=ride":
				tune = stwRidePet
			}
			if tune != "" {
				args = args[:len(args)-1]
			}
		}
		settings := args[1:]
		var choices []string
		if len(args) == 13 || len(args) == 15 {
			// The three optional supply selectors still follow the ride
			// threshold. Keep the original program intact for later runs.
			choices = args[10:13]
			settings = append(args[1:10:10], args[13:]...)
		}
		recovery, ok := residentScriptRecovery(settings)
		if !ok || tune != "" && !recovery.canTuneSTW(tune) || choices != nil && !w.bindRecoveryChoices(e, &recovery, choices) {
			return true
		}
		run.stwTrial = nil
		if tune != "" {
			w.startSTWTrial(e, run, &recovery, tune)
		}
		run.recovery = &recovery
		run.temporaryRecovery = hasSTWRecoveryOptions(settings)
		if recovery.pauseBelow == 0 {
			run.encounterRecovery = encounterRecoveryState{}
		}
		return false
	case "自动KNPC":
		// NPC fights opened through native dialogue already use the normal battle policy.
		// This client preference never starts a fight or bypasses its dialogue.
		return scriptArg(args, 1) != "0" && scriptArg(args, 1) != "1"
	case "捉宠名称":
		run.catchNames = strings.Trim(scriptArg(args, 1), "()")
	case "捉宠等级":
		run.catchLevel = scriptNumber(scriptArg(args, 1))
	case "捉宠血量":
		run.catchHP = scriptNumber(scriptArg(args, 1))
	case "锁定战宠", "锁定骑宠":
		if on {
			return !w.residentScriptChangePet(e, run, []string{scriptArg(args, 1), strings.TrimPrefix(args[0], "锁定")})
		}
		if args[0] == "锁定战宠" {
			run.battleChosen, run.battleOrder = false, nil
		} else {
			run.mountChosen, run.rideOrder = false, nil
		}
	case "走路步伐", "走动步数", "加速", "脚本延时", "快速延迟", "等待时间", "断线重登", "自动登陆", "缩短等待",
		"关闭特效", "隐藏石器", "屏蔽人物", "自动战斗", "快速战斗", "快速行走", "队伍频道", "对话储存",
		"自动加点", "自动堆叠", "吃智慧果", "吃补血肉":
		return false // Native clock, movement and battle policy already own these.
	default:
		return true
	}
	if run.protect || run.walk || run.fast {
		if run.patrolFloor == 0 {
			run.patrolFloor, run.patrolPoint = e.floor, activities.Point{e.x, e.y}
		}
	} else {
		run.patrolFloor = 0
	}
	return false
}

func (w *World) residentScriptChangePet(e *entity, run *residentScriptRun, a []string) bool {
	name, mode := scriptArg(a, 0), scriptArg(a, 1)
	if name == "战宠" || name == "骑宠" {
		name, mode = mode, name
	}
	ride := mode == "1" || mode == "骑宠"
	slot := scriptNumber(name) - 1
	if slot < 0 && name != "0" {
		for i, p := range e.pets.Pets {
			if p != nil && (p.Name == name || p.displayName() == name) {
				slot = i
				break
			}
		}
	}
	if name == "0" {
		if ride {
			w.dismount(e)
			run.mountChosen, run.rideOrder = true, &scriptPetOrder{Slot: -1}
		} else {
			e.pets.Battle = -1
			run.battleChosen, run.battleOrder = true, &scriptPetOrder{Slot: -1}
		}
		w.petsChanged(e)
		return true
	}
	p := w.petAt(e, slot)
	if p == nil || p.Away || p.HP <= 0 {
		return false
	}
	if ride {
		if e.char.Pig > 0 || w.rideInfo(e, p) != "ok" {
			return false
		}
		run.mountChosen, run.rideOrder = true, &scriptPetOrder{Slot: slot, pet: p}
		if e.pets.Battle == slot && run.battleOrder != nil {
			run.battleOrder = &scriptPetOrder{Slot: -1}
		}
		w.setMountedPet(e, slot)
	} else {
		if slot == e.pets.Ride {
			return false
		}
		e.pets.Battle = slot
		e.pets.Standby &^= 1 << slot
		run.battleChosen, run.battleOrder = true, &scriptPetOrder{Slot: slot, pet: p}
		w.petsChanged(e)
	}
	return true
}

func (w *World) residentScriptShop(e *entity, op string, a []string) bool {
	var shop, opened *entity
	ambiguous := false
	for _, n := range w.floors[e.floor] {
		if n.npc == nil || n.hidden() || !ordinaryAIShop(n) || !residentCounter(n).reached(e.x, e.y) {
			continue
		}
		if point, ok := scriptPoint(a[min(2, len(a)):]); ok && point != (activities.Point{n.x, n.y}) {
			continue
		}
		if e.window != nil && e.window.kind == "shop" && e.window.npc == n.id {
			opened = n
		}
		if shop != nil {
			ambiguous = true
		}
		shop = n
	}
	if opened != nil {
		shop = opened
	} else if shop == nil || ambiguous {
		return false
	}
	name, quantity := scriptArg(a, 0), scriptArg(a, 1)
	count := scriptNumber(quantity)
	if quantity != "*" && (count <= 0 || count > 100) {
		return false
	}
	if op == "sellitem" {
		slot, item := w.residentScriptNamedItem(e, name)
		if item == nil || item.QuestReward || scriptNumber(name) > 0 {
			return false
		}
		if quantity == "*" {
			count = item.count()
		}
		return w.shopSell(e, shop, fmt.Sprintf("%d|%d", slot, count))
	}
	if quantity == "*" {
		count = w.freeBagSlots(e)
	}
	if strings.HasPrefix(name, "feather:") {
		have, _ := w.residentScriptInventory(e, false, name, false)
		count -= have
		if count <= 0 {
			return true
		}
	}
	for i, good := range w.npcShopGoods(shop) {
		if scriptItemMatches(good.def, good.def.Name, name) || i+1 == scriptNumber(name) {
			if good.price > 0 {
				// The carried ticket or usable battle pet can change on the way here.
				if name == "feather:5000" && isResident(e) {
					if run := e.aiActor.resident.script; run != nil && run.entryID == fordBrachios && !run.fordAssigned && w.fordCaptureBlocked(e) {
						return false
					}
				}
				count = min(count, w.residentDiscretionaryGold(e)/good.price)
			}
			return count > 0 && w.shopBuy(e, shop, fmt.Sprintf("%d|%d", i+1, count))
		}
	}
	return false
}

func (w *World) residentScriptPickup(e *entity, name string) bool {
	if w.freeBagSlots(e) == 0 {
		return false
	}
	for _, o := range w.floors[e.floor] {
		if o.ground != nil && o.ground.item != nil && chebyshev(e, o) <= 1 &&
			(name == "*" || w.itemName(o.ground.item) == name) && w.pickOne(e, o) {
			return true
		}
	}
	return false
}

func (run *residentScriptRun) holdWildBattleWait(e *entity, now time.Time, paused bool) bool {
	if paused && run.pc >= 0 && run.pc < len(run.script.Code) {
		line := run.script.Code[run.pc]
		if len(line) == 2 && line[0] == "encounter" {
			count := scriptNumber(run.args(e, line[1:])[0])
			if count > 0 && count <= 100 &&
				(run.waitPC != run.pc || run.battlesCompleted-run.encounterStart < count) {
				if run.encounterPausedAt.IsZero() {
					run.encounterPausedAt = now
				}
				return true
			}
		}
	}
	if !run.encounterPausedAt.IsZero() {
		duration := now.Sub(run.encounterPausedAt)
		run.expires = run.expires.Add(duration)
		if run.waitPC == run.pc {
			run.waitUntil = run.waitUntil.Add(duration)
		}
		run.encounterPausedAt = time.Time{}
	}
	return false
}

func (w *World) residentScriptBattleWait(e *entity, run *residentScriptRun, op string, args []string) bool {
	count := 0
	if op == "encounter" {
		count = scriptNumber(scriptArg(args, 0))
		if len(args) != 1 || count < 1 || count > 100 {
			w.finishResidentScript(e, "遇敌次数须在 1 到 100 之间", false)
			return true
		}
	} else if len(args) != 0 {
		w.finishResidentScript(e, "等待战斗不接受参数", false)
		return true
	}
	now := w.now()
	if run.waitPC != run.pc {
		timeout := 90 * time.Second
		if count > 0 {
			timeout = 5 * time.Minute
		}
		run.waitPC, run.waitUntil = run.pc, now.Add(timeout)
		run.encounterStart = run.battlesCompleted
	}
	if count > 0 && run.battlesCompleted-run.encounterStart >= count {
		run.advance()
		return false
	}
	if count == 0 && run.battlesCompleted > run.battleWaitCursor {
		run.battleWaitCursor = run.battlesCompleted
		run.advance()
		return false
	}
	if !now.Before(run.waitUntil) {
		w.retryResidentScript(e, "等待战斗结果超时", "")
		return true
	}
	run.stagnant = 0
	if count > 0 {
		if w.game.Battle == nil || w.game.Battle.AreaAt(e.floor, e.x, e.y) == nil || w.encounterBlocked(e) {
			w.finishResidentScript(e, "当前位置不能走动遇敌", false)
			return true
		}
		if run.patrolFloor != e.floor {
			run.patrolFloor, run.patrolPoint = e.floor, activities.Point{e.x, e.y}
		}
		w.residentScriptPatrol(e, run)
	}
	return true
}

func (w *World) residentScriptPatrol(e *entity, run *residentScriptRun) {
	if w.game.Battle == nil || e.floor != run.patrolFloor || e.fight != nil || w.encounterBlocked(e) {
		return
	}
	x, y := run.patrolPoint[0], run.patrolPoint[1]
	area := w.game.Battle.AreaAt(e.floor, x, y)
	if area == nil || area.ProbMax <= 0 {
		return
	}
	if entry := w.aiActors.scripts[run.entryID]; entry != nil && entry.Category == "练级" && !run.catch {
		anchor := aiWaypoint{x: x, y: y}
		keep := w.residentTrainingSpotAllowed(e, area)
		if keep && w.game.Battle.AreaAt(e.floor, e.x, e.y) == area {
			goal, allowed := w.monitorResidentTraining(e, area, anchor)
			keep = allowed && w.game.Battle.AreaAt(e.floor, goal.x, goal.y) == area
			if keep {
				e.aiActor.goal = "train"
			}
		}
		if !keep {
			e.stay = false
			w.finishResidentScript(e, "当前怪群的练级经验不合适，开始换点", false)
			w.seekResidentTraining(e)
			return
		}
	}
	if (e.x != x || e.y != y) && run.protect {
		w.walkAIResident(e, aiWaypoint{x: x, y: y})
		return
	}
	run.patrolEncounter = area
	if run.stationaryWithoutItem {
		if e.x != x || e.y != y {
			w.walkAIResident(e, aiWaypoint{x: x, y: y})
		} else {
			w.assistStationary(e, &run.assistNext)
		}
		return
	}
	if run.fast && e.stay {
		return // The real stay-encounter timer handles it.
	}
	if run.fast && e.x == x && e.y == y {
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			def := w.itemDef(e.inv[slot])
			if def == nil || def.Field == 1 {
				continue
			}
			if (def.UseFunc == "ITEM_useEncounter" || def.UseFunc == "ITEM_useDeathcounter" && deathCounterActivatesOnFloor(def, e.floor)) &&
				w.residentScriptUseItem(e, []string{fmt.Sprint(slot - data.EquipSlots + 1)}) {
				return
			}
		}
		if w.Rules.EncounterRate > 0 {
			w.assistStationary(e, &run.assistNext)
			return
		}
	}
	run.assistNext = time.Time{}
	radius := 3
	if run.protect {
		radius = 1
	}
	for dir, offset := range MOVE {
		nx, ny := e.x+offset[0], e.y+offset[1]
		if max(abs(nx-x), abs(ny-y)) > radius || !w.residentCanStep(e, nx, ny) {
			continue
		}
		if other := w.game.Battle.AreaAt(e.floor, nx, ny); other != nil && other.Index == area.Index {
			w.movePlayer(e, e.x, e.y, dir)
			return
		}
	}
}

func (w *World) playerOnScriptTarget(floor int, point activities.Point) bool {
	for _, other := range w.players {
		if other.aiActor == nil && other.floor == floor && other.x == point[0] && other.y == point[1] && !other.hidden() {
			return true
		}
	}
	return false
}
