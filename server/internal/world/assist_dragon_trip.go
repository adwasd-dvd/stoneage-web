package world

import (
	"crypto/sha256"
	"fmt"
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

type dragonReward struct {
	id, road, name string
	item, x, y     int
	digest         string
}

var dragonRewards = []dragonReward{
	{playerQuestPrefix + "dragon-spear", dragonSpear, "龙之枪", 2460, 23, 6, "99f1fcf1f37372d983a7ef585191adc9126531e50d7c24e360b4567149756bfe"},
	{playerQuestPrefix + "dragon-mail", "dragon-mail", "龙之铠", 2461, 41, 14, "0db818eb85049256d09ab6458138ce2b0d4698286cfe551979348beee7a2461d"},
	{playerQuestPrefix + "dragon-robe", "dragon-robe", "龙之衣", 2462, 7, 8, "bdf7627ccf096a11d11b1266dc714d28525b05cec510bdfe4cc5af403a934108"},
}

var dragonSites = []gemSite{
	{20804, 15, 39, 261, 562, 2457, "疾速"},
	{20805, 40, 41, 262, 560, 2458, "刚气"},
	{20806, 42, 12, 263, 559, 2459, "钢格"},
}
var dragonInputs = []int{2457, 2458, 2459, 2505}

func dragonChoice(id string) *dragonReward {
	for i := range dragonRewards {
		if dragonRewards[i].id == id {
			return &dragonRewards[i]
		}
	}
	return nil
}
func dragonReserved(id int) bool { return id == 2505 || id >= 2457 && id <= 2459 }
func (w *World) dragonGap(e *entity) string {
	if e.party != nil {
		return "龙洞请单人进行"
	}
	if e.eventDone(17) {
		return "已兑换龙洞奖励"
	}
	for _, it := range e.inv[:data.EquipSlots] {
		if it != nil && dragonReserved(it.ID) {
			return "请将笛子和三玉放入背包"
		}
	}
	for _, id := range dragonInputs {
		if w.countItem(e, id) > 1 {
			return "请先寄存重复的笛子和龙之玉"
		}
	}
	if w.hasItem(e, 2505) && !e.eventNow(17) {
		return "笛子与任务不符，请手动核对"
	}
	if e.eventNow(17) && !w.hasItem(e, 2505) {
		return "请先检查寄存，遗失可到一楼守护者处补领笛子"
	}
	return ""
}

const dragonUliFeather = 13071

func dragonDeparture(floor int) bool { return floor == 3412 || floor == 3400 }

// Bind the confirmation to the single ticket and the original landing tile.
// Recheck cargo and inventory immediately before consuming it.
func (w *World) dragonTicket(e *entity) (int, string) {
	return w.dragonFlightSlot(e, dragonUliFeather)
}

func (w *World) dragonFlightSlot(e *entity, id int) (int, string) {
	dest, landing, village, alternative := 3300, "0 3300 69 51", "乌鲁力", "，或从乌鲁力村出发"
	if id == dragonJajaFeather {
		dest, landing, village, alternative = 3000, "0 3000 94 97", "加加村", ""
	}
	return w.singleQuestFlightSlot(e, id, dest, landing, village, alternative)
}
func (w *World) dragonEntry(e *entity, d *dragonReward) (proto.AssistScript, *gemTrip) {
	a := proto.AssistScript{ID: d.id, Title: "龙洞任务 · 换" + d.name, Category: "任务", Folder: "版本任务 › 1.82", Native: true, Purpose: "乌鲁力村单人出发，持笛打三玉，过七楼守卫。三种奖励只能选一件，确认后将交出三玉和笛子换" + d.name + "。", Reason: w.dragonGap(e)}
	if a.Reason != "" {
		return a, nil
	}
	if !dragonDeparture(e.floor) && !fromUli(e.floor) && (e.floor != 200 || e.x < 420 || e.x > 530 || e.y < 720 || e.y > 790) && (e.floor < 20801 || e.floor > 20807) {
		a.Reason = "请从乌鲁力村出发"
		return a, nil
	}
	trip := &gemTrip{}
	need := 0
	for i, id := range dragonInputs {
		def := w.game.Items[id]
		if def == nil || w.game.Items[d.item] == nil {
			a.Reason = "缺少龙洞道具资料"
			return a, nil
		}
		trip.held[i] = w.hasItem(e, id)
		if !trip.held[i] {
			need++
		}
		a.MaterialIDs = append(a.MaterialIDs, id)
		a.Materials = append(a.Materials, def.Name+" 1 件")
	}
	if w.freeBagSlots(e) < need {
		a.Reason = fmt.Sprintf("请至少留 %d 格背包空位", need)
		return a, nil
	}
	road := func(id string) {
		legs := w.gemRoad(id)
		if len(legs) == 0 {
			a.Reason = "缺少龙洞路线 " + id
		}
		trip.legs = append(trip.legs, legs...)
	}
	talk := func(f, x, y int, action, title string) {
		trip.legs = append(trip.legs, gemLeg{title: title, route: activities.Route{Floor: f, At: activities.Point{x, y}, Action: action}})
	}
	if dragonDeparture(e.floor) {
		if _, why := w.dragonTicket(e); why != "" {
			a.Reason = why
			return a, nil
		}
		a.Purpose = "先消耗一张乌鲁力单人羽毛。" + a.Purpose
		a.MaterialIDs = append(a.MaterialIDs, dragonUliFeather)
		a.Materials = append(a.Materials, "乌鲁力单人羽毛 1 张")
		trip.legs = append(trip.legs, gemLeg{title: "使用单人羽毛飞往乌鲁力村", route: activities.Route{Floor: e.floor, To: 3300, Action: "feather"}, feather: dragonUliFeather})
	}
	if e.floor == wuliClinicFloor {
		a.Purpose = "从乌鲁力医院步行出村，无需羽毛。" + a.Purpose
		trip.legs = append(trip.legs, gemLeg{title: "走出乌鲁力医院", route: activities.Route{Floor: wuliClinicFloor, At: activities.Point{11, 15}, To: wuliVillageFloor, Action: "walk"}})
	}
	road("dragon-flute")
	if !trip.held[3] {
		if e.floor > 20801 {
			a.Reason = "请先回一楼找守护者领笛"
			return a, nil
		}
		talk(20801, 13, 63, "request", "向守护者领龙之魅笛")
	}
	for i, key := range []string{"dragon-speed", "dragon-power", "dragon-armor"} {
		site := &dragonSites[i]
		road(key)
		if trip.held[i] {
			continue
		}
		if e.floor > site.floor {
			a.Reason = "请先回到" + site.name + "之龙所在层"
			return a, nil
		}
		trip.legs = append(trip.legs, gemLeg{title: "寻找" + site.name + "之龙", site: site, route: activities.Route{Floor: site.floor, At: activities.Point{site.x, site.y}, Action: "encounter", Encounter: site.area}})
	}
	road("dragon-gate")
	talk(20807, 11, 37, "gate", "带三玉通过守卫")
	after := len(trip.legs)
	road(d.road)
	talk(20807, d.x, d.y, "submit", "交三玉和龙之魅笛换"+d.name)
	if a.Reason != "" {
		return a, nil
	}
	// Both sides of the guard are on floor seven. Rejoin past the guard
	// only when its landing tile is reachable without a warp.
	if e.floor == 20807 && (e.x == 13 && e.y == 35 || len(w.findAIResidentPath(e, e.x, e.y, aiWaypoint{x: 13, y: 35}, 400, false)) > 0) {
		trip.legs = trip.legs[after:]
	}
	for len(trip.legs) > 0 && trip.legs[0].route.Floor != e.floor {
		trip.advance()
	}
	if len(trip.legs) == 0 {
		a.Reason = "无法接续龙洞路线"
		return a, nil
	}
	for _, l := range trip.legs {
		if len(a.Steps) == 0 || a.Steps[len(a.Steps)-1] != l.title {
			a.Steps = append(a.Steps, l.title)
		}
	}
	return a, trip
}

func (w *World) residentDragon(e *entity) (proto.AssistScript, float64) {
	none := proto.AssistScript{}
	if e.floor == 20807 && e.eventDone(17) {
		// Don't spend a village ticket on an unrelated later visit.
		if !w.hasItem(e, 2460) && !w.hasItem(e, 2461) && !w.hasItem(e, 2462) {
			return none, 0
		}
		if !w.residentIslandQuestAvailable(e) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: dragonReturnID}) {
			return none, 0
		}
		a := w.dragonReturnEntry(e)
		if a.Reason != "" {
			return none, 0
		}
		return a, 6
	}
	if !dragonDeparture(e.floor) && !fromUli(e.floor) && !(e.floor >= 20801 && e.floor <= 20807) && e.floor != 200 || e.eventDone(17) || !w.residentIslandQuestReady(e) {
		return none, 0
	}
	if e.floor == 200 && (e.x < 420 || e.x > 530 || e.y < 720 || e.y > 790) {
		return none, 0
	}
	if e.floor == wuliClinicFloor {
		// Only extend a completed delivery. Never interrupt a Marlon trip.
		r := e.aiActor.resident
		if !w.hasItem(e, 1264) || !w.hasItem(e, 2447) || w.hasItem(e, 2449) || r.marlon != nil || r.marlonPrep != nil {
			return none, 0
		}
		// With both Jaja and Tam Tam flights ready after logging, let
		// the hunt compete on its merits. Keep the old tiger-first route
		// when those onward flights or their unfinished errand are absent.
		if q, ok := w.planMarlonDeparture(e); ok && w.marlonApproachOpen(e, q) && !w.dragonBeforeMarlon(e) {
			return none, 0
		}
	}
	if dragonDeparture(e.floor) {
		// Do not redirect other village errands or interrupt a tiger delivery.
		if e.aiActor.resident.marlon != nil || !(w.hasItem(e, 2451) || w.hasItem(e, 2452) || w.hasItem(e, 2453) || w.hasItem(e, 2454)) {
			return none, 0
		}
	}
	return w.residentDragonHunt(e)
}

// Evaluate the hunt after the caller has checked the departure and commitments.
func (w *World) residentDragonHunt(e *entity) (proto.AssistScript, float64) {
	none := proto.AssistScript{}
	r := e.aiActor.resident
	if dragonChoice(r.lastScript) != nil && w.now().Before(r.lastScriptUntil) {
		return none, 0
	}
	missing := 0
	for _, site := range dragonSites {
		if w.hasItem(e, site.item) {
			continue
		}
		if w.residentDownBlocked(e, site.area) || w.residentSharedTrainingDanger(e, site.area) {
			return none, 0
		}
		missing++
	}
	if !w.residentHuntReady(e, missing) {
		return none, 0
	}
	var best *dragonReward
	score := 0
	for i, d := range dragonRewards {
		if w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: d.id}) {
			return none, 0
		}
		def := w.game.Items[d.item]
		if def == nil {
			continue
		}
		slot := data.EquipSlot(def.Type)
		if slot < 0 || w.canEquip(e, residentEquipmentQuote(def), slot) != nil {
			continue
		}
		value := w.residentEquipmentOfferValue(def) - w.residentItemValue(e.inv[slot])
		if best == nil || value > score {
			best = &dragonRewards[i]
			score = value
		}
	}
	if best == nil {
		return none, 0
	}
	a, _ := w.dragonEntry(e, best)
	if a.Reason != "" {
		return none, 0
	}
	if e.eventNow(17) {
		return a, 6
	}
	return a, 5
}

func (w *World) dragonTripCheck(e *entity, trip *gemTrip) (int, string) {
	if why := w.dragonGap(e); why != "" {
		return 0, why
	}
	if len(trip.legs) == 0 || trip.legs[0].route.Floor != e.floor {
		return 0, "请重新核对龙洞路线"
	}
	need := 0
	for i, id := range dragonInputs {
		if !w.hasItem(e, id) {
			if trip.held[i] {
				return 0, "龙之玉或笛子已移出，请重新确认"
			}
			need++
		}
	}
	return need, ""
}

func (w *World) stepDragon(e *entity, t *playerAssistTask, d *dragonReward) {
	trip := t.gems
	stop := func(s string) { w.finishPlayerAssistTask(e, "stopped", s) }
	need, why := w.dragonTripCheck(e, trip)
	if why != "" {
		stop(why)
		return
	}
	l := trip.legs[0]
	r := l.route
	t.sendStatus(e, "running", l.title, false)
	if w.tickFieldRecovery(e) {
		return
	}
	if policy, state := e.fieldRecoveryPolicy(); state.paused {
		w.pausePlayerAssistUntil(e, state.pauseTrigger, "请先恢复体力", assistResumeCondition{encounterHP: policy.resumeAt})
		return
	}
	if r.Action == "feather" {
		slot, why := w.dragonTicket(e)
		if why != "" {
			stop(why)
			return
		}
		if w.freeBagSlots(e) < need {
			stop("请核对龙洞背包空位")
			return
		}
		w.useWarp(e, slot, w.itemDef(e.inv[slot]))
		if e.floor != r.To {
			stop("羽毛未送达，请核对飞行条件")
			return
		}
		// After landing only the four exchange items remain authorized.
		t.start.ConfirmItems = t.start.ConfirmItems[:len(dragonInputs)]
		trip.advance()
		return
	}
	if r.Action == "walk" || r.Action == "encounter" {
		w.stepJadeRoute(e, t, 2457)
		return
	}
	hash := d.digest
	step := activities.Step{Target: r, DialogueEvent: 17, DialogueType: "exchange"}
	switch r.Action {
	case "request":
		if w.freeBagSlots(e) == 0 || e.eventNow(17) {
			stop("请核对领笛条件和背包空位")
			return
		}
		hash = "350735c14e28a82c6c23478c431bb5bb646ddcf15e47c95469becf0976892707"
		step.Target.Action = "exchange"
		step.DialogueType = "request"
	case "gate", "submit":
		for _, id := range dragonInputs {
			if w.countItem(e, id) != 1 {
				stop("请核对笛子和三玉")
				return
			}
		}
		if r.Action == "gate" {
			hash = "51aef7787a6f51f1e3069d3e3d66b54e81e10def4314a8521ae5ec57c0f4b408"
			step = activities.Step{Target: r}
		} else {
			step.Target.Action = "exchange"
		}
	default:
		stop("请核对龙洞对话")
		return
	}
	var n *entity
	for _, p := range w.floors[e.floor] {
		if p.npc != nil && p.x == r.At[0] && p.y == r.At[1] && !p.hidden() && fmt.Sprintf("%x", sha256.Sum256([]byte(p.npc.Arg))) == hash {
			n = p
			break
		}
	}
	if n == nil {
		stop("龙洞 NPC 已变化，请核对")
		return
	}
	goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, r, goal)
		return
	}
	before := w.countItem(e, d.item)
	t.answering = true
	res := e.captureResidentNPC()
	defer func() { t.answering = false; e.residentNPC = nil }()
	w.runAssistDialogue(e, t, step, n, res)
	if e.window != nil && e.window.npc == n.id {
		w.dismissWindow(e)
	}
	switch {
	case r.Action == "request" && e.eventNow(17) && w.countItem(e, 2505) == 1:
		trip.held[3] = true
		trip.advance()
	case r.Action == "gate" && e.x == 13 && e.y == 35:
		trip.advance()
	case r.Action == "submit" && e.eventDone(17) && w.countItem(e, d.item) == before+1:
		w.finishPlayerAssistTask(e, "done", "已领取"+d.name)
	default:
		stop(res.describe("龙洞对话未完成，请核对条件"))
	}
}

const dragonReturnID = playerQuestPrefix + "dragon-return"
const dragonJajaFeather = 13063

func (w *World) dragonReturnSlot(e *entity) (int, string) {
	if e.floor != 20807 || !e.eventDone(17) {
		return -1, "请先在龙洞七楼完成兑换"
	}
	if e.party != nil {
		return -1, "请单人返回加加村"
	}
	return w.dragonFlightSlot(e, dragonJajaFeather)
}

func (w *World) dragonReturnEntry(e *entity) proto.AssistScript {
	_, why := w.dragonReturnSlot(e)
	return proto.AssistScript{ID: dragonReturnID, Title: "龙洞领奖后返回加加村", Native: true, Category: "任务", Folder: "版本任务 › 1.82", Purpose: "从七楼用单人羽毛返回加加村，不自动购票。", Reason: why, Materials: []string{"加加村单人羽毛 1 张"}, MaterialIDs: []int{dragonJajaFeather}}
}

func (w *World) stepDragonReturn(e *entity) {
	slot, why := w.dragonReturnSlot(e)
	if why != "" {
		w.finishPlayerAssistTask(e, "stopped", why)
		return
	}
	w.useWarp(e, slot, w.itemDef(e.inv[slot]))
	if e.floor != 3000 {
		w.finishPlayerAssistTask(e, "stopped", "羽毛未送达，请核对飞行条件")
		return
	}
	w.finishPlayerAssistTask(e, "done", "已返回加加村")
}

func (w *World) dragonBeforeMarlon(e *entity) bool {
	if !e.eventDone(18) || !e.eventDone(19) || !w.hasItem(e, 2481) || e.eventNow(1) || w.haroFeather(e) < 0 ||
		w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: dragonReturnID}) {
		return false
	}
	if _, why := w.dragonFlightSlot(e, dragonJajaFeather); why != "" {
		return false
	}

	// Quote the herb job at the village reached on foot. This checks
	// conflicting quests, dialogue, ticket, cooldown and work restrictions
	// without granting the dragon reward or changing the real traveller.
	probe := *e
	probe.floor, probe.x, probe.y = 3100, 81, 70
	_, score := w.residentHaro(&probe)
	return score > 0
}
