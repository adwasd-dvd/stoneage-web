package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const (
	mmClaim                        = "quest:mm-claim"
	mmRaise                        = "quest:mm-raise-79"
	mmFull                         = "quest:mm-full-79"
	mmSceneryOnly                  = "quest:mm-scenery"
	mmFeedOnly                     = "quest:mm-feed"
	mmSceneryHint                  = "单人到景点自动放出、对话、收回。只解当前上限，成功即停。65 级请留三个背包空位接花。"
	mmFeedHint                     = "已有成长项链可直接喂。带灵石到渔村祖母处随机镶嵌。逐次确认，只喂净增且无减项的项链。最迟 73 级使用，不会打石或练级。"
	mmBless                        = "quest:mm-bless-battle"
	mmCollect                      = "quest:mm-collect-"
	mmConsent     assistTaskReason = "confirm_mm"
)

// An MM goal only lives on the current connection. Reopening the catalog
// re-reads the roster, the cap, quest events and items. It grants no consent.
type playerMMGoal struct {
	slot            int
	pet             *Pet
	pair            *petBlessing
	hunt            stoneHunt
	before          int
	encounter       *data.EncountArea
	nursery         *aiResidentCircuit
	until           time.Time
	level, exp, cap int
	sceneryCap      int // fixed at selection, including while a child walks
	fed             int
	lastWalk        string
	offer           mmOffer
	approved        bool
}

func mmHuntForGoal(id string) stoneHunt {
	if suffix, ok := strings.CutPrefix(id, mmCollect); ok {
		return mmHunts["mm-stone-"+suffix]
	}
	return stoneHunt{}
}

func isMMGoal(id string) bool {
	return id == mmClaim || id == mmRaise || id == mmFull || id == mmSceneryOnly || id == mmFeedOnly || id == mmBless || mmHuntForGoal(id).Item != 0
}

func (w *World) mmGoalEntries(e *entity) []proto.AssistScript {
	if e.aiActor != nil || e.inv == nil || e.pets == nil {
		return nil
	}
	var out []proto.AssistScript
	add := func(id, title, purpose, reason string) {
		out = append(out, proto.AssistScript{ID: id, Title: "MM · " + title, Category: "任务", Native: true, Folder: "玛蕾菲雅 › 专训", Purpose: purpose, Reason: reason})
	}
	slot, m, why := journeyPet(e)
	if m == nil && why == "" && !e.eventDone(70) && !w.groundMarefia(e) {
		guide := w.shinzoKnowledge(e, shinzoQuest)
		if !e.eventDone(4) || guide.Phase == "unconfirmed" {
			why = guide.Next
		}
		add(mmClaim, "领取一代 MM", "按找新藏进度接续，交道具、用票和挑战前确认。"+guide.Next, why)
		return out
	}
	if m == nil || why != "" || m.incubating() || w.groundMarefia(e) {
		return nil
	}
	info := fmt.Sprintf("宠物栏第 %d 格「%s」%d/%d 级。", slot+1, m.displayName(), m.Level, m.LimitLevel)
	if m.Level >= 79 {
		why = w.petBlessingAdvice(e)
		if why == "" {
			p := w.petAt(e, e.pets.Battle)
			info += fmt.Sprintf("目标为第 %d 格战宠「%s」%d 级。", e.pets.Battle+1, p.displayName(), p.Level)
		}
		add(mmBless, "转生指定战宠", info+"先指定战宠，精灵王处由本人核名确认。将交出 MM，清除对应灵石和灵项链，战宠回到 1 级。人物不转生。", why)
		return out
	}
	training := info + "单人，将 MM 设为战宠后在可遇敌区练至当前上限，到景点自动对话并收回。需转场、补给或接管时暂停。"
	full := m.Alloc == [4]int{50, 50, 50, 50}
	warning := ""
	if !full {
		warning = "普通培养不等满石，74 级起不能再补成长点。"
	}
	add(mmRaise, "培养到 79 级", training+warning, "")
	if !full && m.Level >= 74 {
		why = mmStoneProgress(m)
	}
	add(mmFull, "满石培养到 79 级", training+"70 级起未满石先停练。按缺项收集，逐次确认镶嵌和净增无减项的喂养。"+mmStoneProgress(m), why)
	reason := ""
	floor, next := w.marefiaScenery(m.TempNo, m.LimitLevel, e.floor)
	switch {
	case m.Level != m.LimitLevel:
		reason = fmt.Sprintf("当前 %d 级，请先练到上限 %d 级再看风景。", m.Level, m.LimitLevel)
	case floor == 0 || next <= m.LimitLevel:
		reason = "请先核对 MM 的原生等级上限。"
	case !w.sceneryPetAvailable(e, slot, m.Level):
		reason = "请核对收宠资格，并解除骑乘或其他占用。"
	case m.Level == 65 && w.freeBagSlots(e) < 3:
		reason = "请先留三个背包空位接收三朵花。"
	}
	scene := info + mmSceneryHint
	if floor != 0 && next > m.LimitLevel {
		scene += fmt.Sprintf("本段景点地图 %d，目标上限 %d 级。", floor, next)
	}
	add(mmSceneryOnly, "自动看风景", scene, reason)
	reason = ""
	if full || m.Level >= 74 {
		reason = mmStoneProgress(m)
	}
	add(mmFeedOnly, "自动镶嵌与智能喂养", info+mmFeedHint+"镶嵌须本人完成成人礼、新藏和祖母领宠，携带任务项链 #19624。"+mmStoneProgress(m), reason)
	for _, s := range MarefiaStoneReferences() {
		h := mmHunts[s.Script]
		if !h.needsGrowth(e) {
			continue
		}
		reason := ""
		if !h.ready(w, e) || w.freeBagSlots(e) < 2 {
			reason = fmt.Sprintf("需单人、成人礼、人物 %d 级、任务项链 #19624 和两个背包空位。", s.Gate.MinLevel)
		}
		add(mmCollect+strings.TrimPrefix(s.Script, "mm-stone-"), "收集"+s.Name, fmt.Sprintf("从%s出发或在地图 %d 继续。到猎场原地遇敌找%s，新增一颗即停。", s.Gate.Village, s.Floor, s.Carrier), reason)
	}
	return out
}

func (w *World) startPlayerMM(e *entity, c proto.AssistTaskControl) (*playerAssistTask, assistTaskResult) {
	t := &playerAssistTask{start: c, kind: assistKindCampaign, plan: activities.Plan{ID: strings.TrimPrefix(c.ID, playerQuestPrefix), Title: "MM · 专训", Solo: true}}
	for _, entry := range w.mmGoalEntries(e) {
		if entry.ID != c.ID {
			continue
		}
		t.plan.Title = entry.Title
		if entry.Reason != "" {
			return nil, t.rejectStart(e, assistReasonUnavailable, entry.Reason)
		}
		if e.busy() || e.window != nil || e.party != nil || e.bus != nil || e.follow != nil || e.char.HP == 0 || w.battleScreenOpen(e) {
			return nil, t.rejectStart(e, assistReasonBusy, "请结束交互，收回跟宠后单独行动")
		}
		slot, m, _ := journeyPet(e)
		q := &playerMMGoal{slot: slot, pet: m, hunt: mmHuntForGoal(c.ID), until: w.now().Add(2 * time.Hour)}
		if c.ID == mmSceneryOnly {
			q.sceneryCap = m.LimitLevel
		}
		if q.hunt.Item != 0 {
			q.before = w.countItem(e, q.hunt.Item)
		}
		if c.ID == mmBless {
			q.pair = battlePetBlessing(e, w.shinzoContactAt(spiritKingFloor, petBlessingKing), w.petAt(e, e.pets.Battle), m)
		}
		t.mm = q
		e.assist.stopStationary()
		e.assistOffer = nil
		e.assistTask = t
		t.sendStatus(e, "running", entry.Purpose, true)
		return t, t.result()
	}
	return nil, t.rejectStart(e, assistReasonUnavailable, "请刷新 MM 目标，核对本人的宠物和当前进度")
}

func (q *playerMMGoal) matches(e *entity) bool {
	if e.aiActor != nil || e.pets == nil || e.inv == nil {
		return false
	}
	slot, m, why := journeyPet(e)
	if q.sceneryCap != 0 && (m == nil || m.LimitLevel != q.sceneryCap || m.Level != q.sceneryCap) {
		return false
	}
	return why == "" && m == q.pet && slot == q.slot && (m == nil || !m.incubating()) && (q.pair == nil || q.pair.stillTravelling(e))
}

// A child runs through the normal task executor, including its route
// preflight and pause controls. Only normal completion returns to this goal.
// Never pass any ticket, purchase, pet or exchange approval to a child.
func (w *World) mmLeg(e *entity, t *playerAssistTask, id, hint string) {
	q := t.mm
	if id == "" || id == q.lastWalk || !(shinzoGuideID(id) || mmPracticeWalk(id) || sceneryLevel(id) != 0 || mmHunts[id].Item != 0 || id == flightStop || id == "quest:dark-cave-entry" || id == "quest:dark-cave-maze" || id == "quest:dark-cave-upper") {
		q.lastWalk = ""
		w.pausePlayerAssistTask(e, hint)
		return
	}
	delete(w.assistWalks, e)
	t.path, t.hasRoute = nil, false
	e.assistTask = nil
	child, result := w.startAssistTask(e, proto.AssistTaskControl{ID: id})
	if child == nil {
		e.assistTask = t
		w.pausePlayerAssistTask(e, result.Detail+"。"+hint)
		return
	}
	q.lastWalk = id
	child.mmParent = t
}

func (w *World) stepPlayerMM(e *entity, t *playerAssistTask) {
	q := t.mm
	q.encounter = nil
	if !q.matches(e) || w.groundMarefia(e) {
		w.finishPlayerAssistTask(e, "stopped", "MM 或指定战宠已变更，请重新选择")
		return
	}
	// An active training run can take many hours. Limit stalls, never
	// the total duration of a run which is still earning experience.
	if m := q.pet; m != nil && q.hunt.Item == 0 && q.pair == nil && (m.Level > q.level || m.LimitLevel > q.cap || m.Exp > q.exp) {
		q.level, q.cap, q.exp = m.Level, m.LimitLevel, m.Exp
		q.until = w.now().Add(2 * time.Hour)
	}
	if !w.now().Before(q.until) {
		w.finishPlayerAssistTask(e, "stopped", "连续两小时未见 MM 专训进展，已停下。核对进度后可重新选择")
		return
	}
	if e.busy() || e.window != nil || e.party != nil || e.bus != nil || e.follow != nil || e.char.HP == 0 {
		w.pausePlayerAssistTask(e, "请恢复体力，结束交互并单独行动后继续")
		return
	}
	if t.start.ID == mmClaim {
		w.stepMMClaim(e, t)
		return
	}
	if q.pair != nil {
		w.stepMMBless(e, t)
		return
	}
	if q.hunt.Item != 0 {
		if w.countItem(e, q.hunt.Item) > q.before {
			w.finishPlayerAssistTask(e, "done", "已取得"+q.hunt.Name+"，停止遇敌")
			return
		}
		w.stepMMHunt(e, t, q.hunt)
		return
	}
	m := q.pet
	if t.start.ID == mmFeedOnly || t.start.ID == mmFull && m.Alloc != [4]int{50, 50, 50, 50} && m.Level >= 70 {
		w.stepMMStones(e, t)
		return
	}
	if m.Level == 79 && m.LimitLevel == 79 {
		w.finishPlayerAssistTask(e, "done", "MM 已到 79 级。"+mmStoneProgress(m))
		return
	}
	if m.Level > m.LimitLevel || m.LimitLevel > 79 || m.LimitLevel < 10 {
		w.finishPlayerAssistTask(e, "stopped", "请先核对 MM 的原生等级上限")
		return
	}
	if w.mmNursery(e, t) || w.mmTransfer(e, t) {
		return
	}
	if m.Level == m.LimitLevel {
		pick := w.pickSceneryPet(e, m.Level, e.floor, false)
		if pick.pet == m {
			if reason := w.petDropBlock(e, q.slot); reason != "" {
				w.pausePlayerAssistTask(e, reason)
				return
			}
			detail, ok := w.runMMScenery(e, pick)
			if !ok {
				w.pausePlayerAssistTask(e, detail)
				return
			}
			if q.sceneryCap != 0 {
				w.finishPlayerAssistTask(e, "done", detail+"，本次看风景已结束")
				return
			}
			q.lastWalk = ""
			t.sendStatus(e, "running", detail, true)
			return
		}
	} else if w.canMMEncounter(e) {
		if e.pets.Battle != q.slot || e.pets.Ride == q.slot {
			w.pausePlayerAssistTask(e, "请将本次 MM 单独设为战宠后继续")
			return
		}
		area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
		if w.battlePetExperience(e, m, battle.EncounterExpCeiling(w.game.Battle, area, m.Level), expBattlePet) <= 0 {
			w.pausePlayerAssistTask(e, "此处无法取得练宠经验，请先换区")
			return
		}
		w.mmEncounter(e, t, fmt.Sprintf("MM 专训 · %d/%d 级", m.Level, m.LimitLevel))
		return
	}
	id, hint := w.mmJourneyChoice(e, false)
	w.mmLeg(e, t, id, hint)
}

func (w *World) canMMEncounter(e *entity) bool {
	if w.game.Battle == nil || w.Rules.EncounterRate <= 0 || w.encounterBlocked(e) {
		return false
	}
	a := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	return a != nil && a.ProbMax > 0
}

func (w *World) mmEncounter(e *entity, t *playerAssistTask, detail string) {
	if w.tickFieldRecovery(e) {
		return
	}
	if w.belowEncounterHP(e, 50) {
		w.pausePlayerAssistTask(e, "体力不足，恢复后再继续 MM 专训")
		return
	}
	t.sendStatus(e, "running", detail, false)
	t.mm.encounter = w.game.Battle.AreaAt(e.floor, e.x, e.y)
	w.assistStationary(e, &t.nextEncounter)
}

func (w *World) stepMMHunt(e *entity, t *playerAssistTask, h stoneHunt) {
	if !h.ready(w, e) || !h.needsGrowth(e) || w.freeBagSlots(e) < 2 {
		w.pausePlayerAssistTask(e, "请核对成人礼、人物等级、MM 缺项、任务项链和两个背包空位")
		return
	}
	m := t.mm.pet
	if (e.pets.Battle == t.mm.slot || e.pets.Ride == t.mm.slot) && m.LimitLevel > 70 && m.Level < m.LimitLevel {
		w.pausePlayerAssistTask(e, "打石前请换下 MM，避免错过喂养等级")
		return
	}
	if e.floor != h.Floor {
		if e.floor == h.start {
			w.mmLeg(e, t, h.Script, "请先核对"+h.Gate.Village+"出发条件")
			return
		}
		if w.importedAssistRoutes[h.Script].script != nil && h.keeper(w) != nil {
			w.mmFly(e, t, h.start)
			return
		}
		w.pausePlayerAssistTask(e, "请到"+h.Gate.Village+"或对应猎场继续收集"+h.Name)
		return
	}
	if !w.mmAt(e, t, h.X, h.Y, 0, "前往"+h.Name+"猎场") {
		return
	}
	if !w.canMMEncounter(e) {
		w.pausePlayerAssistTask(e, "请核对猎场和避敌状态")
		return
	}
	w.mmEncounter(e, t, "原地遇敌找"+h.Carrier+"，收集"+h.Name)
}

func (w *World) mmAt(e *entity, t *playerAssistTask, x, y, radius int, detail string) bool {
	goal := aiWaypoint{x: x, y: y, radius: radius}
	if goal.reached(e.x, e.y) {
		return true
	}
	t.sendStatus(e, "running", detail, false)
	w.walkPlayerAssistRoute(e, t, activities.Route{Floor: e.floor, At: activities.Point{x, y}, Action: "walk"}, goal)
	return false
}
