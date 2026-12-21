package world

import (
	"crypto/sha256"
	"fmt"
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const cedarID = playerQuestPrefix + "cedar-bracelet"
const cedarPay = 20000
const cedarWorkValue = 5.0

func cedarReserved(id int) bool { return id == 2478 || id == 2468 || id == 2467 }

// The merchant takes every matching item, including extra letters. The
// shorter script and the hero campaign must remain permit-only.
func (w *World) cedarGap(e *entity, wood int) string {
	if e.party != nil {
		return "请单人伐木"
	}
	if e.floor != 3000 && !(e.floor == 200 && e.x >= 530 && e.x <= 580 && e.y >= 350 && e.y <= 399) {
		return "请从加加村或村外伐木点开始"
	}
	for _, it := range e.inv[:data.EquipSlots] {
		if it != nil && cedarReserved(it.ID) {
			return "请先卸下许可证、介绍信和木材"
		}
	}
	if w.countItem(e, 2478) != 1 {
		return "请只带一张采伐许可证，未领证请先办理"
	}
	if w.hasItem(e, 2467) {
		return "赛尚也会收走介绍信，请先寄存"
	}
	if wood > 14 {
		return "请先寄存超过 14 份的木材"
	}
	if e.char.Gold+cedarPay >= maxGold(e.char.Trans) {
		return "请先存入部分石币，领取 20000 后须低于携带上限"
	}
	if free := w.freeBagSlots(e); free < 14-wood {
		return fmt.Sprintf("还需收集 %d 份良质的木材，背包有 %d 格空位，还差 %d 格", 14-wood, free, 14-wood-free)
	}
	if w.game.Items[2481] == nil || w.game.Items[2468] == nil {
		return "缺少木材或杉的手环资料"
	}
	return ""
}

func cedarProgress(wood int) string {
	if wood >= 14 {
		return fmt.Sprintf("现有良质的木材 %d 份，交付只需 14 份", wood)
	}
	return fmt.Sprintf("村外收集良质的木材（%d/14），请为剩下的 %d 份留出 %d 格", wood, 14-wood, 14-wood)
}

func (w *World) cedarEntry(e *entity) proto.AssistScript {
	wood := w.countItem(e, 2468)
	return proto.AssistScript{ID: cedarID, Title: "加加伐木 · 换杉的手环", Native: true, Category: "任务", Folder: "版本任务 › 1.82",
		Purpose:   "持证后另选。单人到加加村外打木，收满 14 份回村交赛尚，得杉的手环和 20000 石币。要为英雄岛留证请勿启动。不会丢弃折断的斧头。",
		Steps:     []string{cedarProgress(wood), "回加加村向赛尚交证和木材"},
		Materials: []string{"采伐许可证 1 张", "良质的木材 14 份"}, MaterialIDs: []int{2478, 2468}, Reason: w.cedarGap(e, wood)}
}

func (w *World) cedarHeroNeedsPermit(e *entity) bool {
	return !e.eventDone(56) && (e.eventNow(56) || e.eventNow(64) || e.eventNow(67) || e.eventDone(55) || e.eventDone(63) || w.hasItem(e, 18554))
}

// Only value the follow-up when the resident can fund both flights from
// its own bag. The permit is earned first and its use is ranked again in Jaja.
func (w *World) cedarAfterJan(e *entity) bool {
	if e.floor != 3406 || !e.eventDone(22) {
		return false
	}
	_, ticket := w.residentScriptNamedItem(e, "feather:3300")
	return ticket != nil && w.canPlanCedar(e)
}

func (w *World) canPlanCedar(e *entity) bool {
	_, ticket := w.residentScriptNamedItem(e, "feather:3000")
	return ticket != nil && w.cedarJobReady(e)
}

func (w *World) cedarJobReady(e *entity) bool {
	if e.eventDone(18) || e.party != nil || residentHasFreight(e) ||
		!w.residentIslandQuestReady(e) || w.cedarHeroNeedsPermit(e) || w.hasItem(e, 2478) || w.hasItem(e, 2467) ||
		w.hasItem(e, 2468) || w.freeBagSlots(e) < 16 || e.char.Gold+cedarPay >= maxGold(e.char.Trans) ||
		w.automaticWarpBlocked(e) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: cedarID}) {
		return false
	}
	return w.cedarBattleReady(e)
}

var cedarSite = activities.Route{Floor: 200, At: activities.Point{548, 372}, Action: "encounter", Encounter: 88}

func (w *World) cedarBattleReady(e *entity) bool {
	probe := *e
	probe.floor, probe.x, probe.y = cedarSite.Floor, cedarSite.At[0], cedarSite.At[1]
	if !w.activityEncounterEnabled(&probe, cedarSite) {
		return false
	}
	pet := w.petAt(e, e.pets.Battle)
	return pet != nil && pet.HP > 0 && !w.residentDownBlocked(e, 88) && !w.residentSharedTrainingDanger(e, 88)
}

func (w *World) residentCedar(e *entity) (proto.AssistScript, float64) {
	none := proto.AssistScript{}
	if e.floor != 3000 && e.floor != 200 || !w.hasItem(e, 2478) || !w.residentIslandQuestReady(e) || w.cedarHeroNeedsPermit(e) {
		return none, 0
	}
	r := e.aiActor.resident
	if r.lastScript == cedarID && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: cedarID}) {
		return none, 0
	}
	a := w.cedarEntry(e)
	if a.Reason != "" {
		return none, 0
	}
	if w.countItem(e, 2468) == 14 {
		return a, 6
	}
	if !w.cedarBattleReady(e) {
		return none, 0
	}
	return a, cedarWorkValue
}

func (w *World) stepCedar(e *entity, t *playerAssistTask) {
	stop := func(s string) { w.finishPlayerAssistTask(e, "stopped", s) }
	wood := w.countItem(e, 2468)
	if why := w.cedarGap(e, wood); why != "" {
		stop(why)
		return
	}
	if isResident(e) && w.cedarHeroNeedsPermit(e) {
		stop("为涛之圣石保留许可证")
		return
	}
	if wood < t.cedarWood {
		stop("木材已移出，请重新确认")
		return
	}
	t.cedarWood = wood
	if w.tickFieldRecovery(e) {
		return
	}
	if p, s := e.fieldRecoveryPolicy(); s.paused {
		w.pausePlayerAssistUntil(e, s.pauseTrigger, "请先恢复体力", assistResumeCondition{encounterHP: p.resumeAt})
		return
	}
	walk := func(to int, at activities.Point, via ...activities.Point) {
		r := activities.Route{Floor: e.floor, At: at, To: to, Action: "walk", Checkpoints: via, FallbackCheckpoints: true}
		w.walkPlayerAssistRouteStep(e, t, r, aiWaypoint{x: at[0], y: at[1], exitFloor: to}, func() {})
	}
	if wood < 14 {
		t.sendStatus(e, "running", fmt.Sprintf("村外收集良质的木材（%d/14）", wood), false)
		if e.floor == 3000 {
			walk(200, activities.Point{56, 118}, activities.Point{90, 94}, activities.Point{60, 115})
			return
		}
		r := cedarSite
		if !w.activityEncounterEnabled(e, r) || w.residentDownBlocked(e, 88) {
			stop("请检查驱魔与遇敌设置")
			return
		}
		if e.x != 548 || e.y != 372 {
			walk(0, r.At)
			return
		}
		if w.belowEncounterHP(e, 40) {
			w.pausePlayerAssistUntil(e, w.encounterHPReason(e, 40), "请先恢复体力", assistResumeCondition{encounterHP: 40})
			return
		}
		w.assistStationary(e, &t.nextEncounter)
		return
	}
	t.sendStatus(e, "running", "回加加村向赛尚交证和十四份木材", false)
	if e.floor == 200 {
		walk(3000, activities.Point{571, 376}, activities.Point{566, 375})
		return
	}
	r := activities.Route{Floor: 3000, At: activities.Point{114, 69}, NPC: "jaruga/event/20501ev5", Action: "exchange"}
	goal := aiWaypoint{x: 114, y: 69, radius: 1}
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, r, goal)
		return
	}
	var n *entity
	for _, p := range w.floors[3000] {
		if p.x == 114 && p.y == 69 && p.npc != nil && !p.hidden() && fmt.Sprintf("%x", sha256.Sum256([]byte(p.npc.Arg))) == "93e7be9e08b907b90c9d15816954d930e0522f50dd24b050bc076e1b75efdc02" {
			n = p
			break
		}
	}
	if n == nil {
		stop("请核对木材商人和奖励条件")
		return
	}
	before, gold := w.countItem(e, 2481), e.char.Gold
	t.answering = true
	res := e.captureResidentNPC()
	defer func() { t.answering = false; e.residentNPC = nil }()
	w.runAssistDialogue(e, t, activities.Step{Target: r, DialogueEvent: -1, DialogueType: "exchange"}, n, res)
	if e.window != nil && e.window.npc == n.id {
		w.dismissWindow(e)
	}
	if w.countItem(e, 2481) == before+1 && e.char.Gold == gold+cedarPay && !w.hasItem(e, 2478) && !w.hasItem(e, 2468) {
		w.finishPlayerAssistTask(e, "done", "获得杉的手环和 20000 石币")
		return
	}
	stop(res.describe("请核对交付情况和背包"))
}
