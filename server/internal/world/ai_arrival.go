package world

import (
	"fmt"
	"slices"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Arrival is an in-memory continuation of a solo resident run. Never infer a
// destination from a translated title, or repeat a hunt after a reconnect.
type arrivalJob struct {
	firstMount bool
	fordMiss   *fordCaptureMiss
	fordCanTry bool
	fish       *katanCatch
	arrivalTarget
	before, beforeSecond int
	need, received       int
	receivedSecond       bool
}

func arrivalFor(p *activities.Script) (arrivalTarget, bool) {
	if s, ok := mmHunts[p.ID]; ok && p.Category == "素材" {
		return arrivalTarget{floor: s.Floor, x: s.X, y: s.Y, item: s.Item}, true
	}
	t, ok := arrivalTargets[p.ID]
	if source := heroMountSource(p.ID); source != "" {
		t, ok = arrivalTargets[source]
	}
	if source := fordMountSource(p.ID); source != "" {
		t, ok = arrivalTargets[source]
	}
	return t, ok && (p.Category == "抓宠" && t.pet != "" || p.Category == "素材" && t.item > 0)
}

func (t arrivalTarget) at(e *entity) bool { return t.floor == e.floor && t.x == e.x && t.y == e.y }

func (w *World) arrivalSpace(e *entity, t arrivalTarget) bool {
	if t.pet != "" {
		return e.pets.free() >= 0 && !slices.Contains(w.Rules.NoEscapeFloors, t.floor)
	}
	return w.freeBagSlots(e) >= 2 && !w.reserveAdultRiteBag(e)
}

func (w *World) beginArrival(e *entity, run *residentScriptRun) bool {
	t, ok := arrivalFor(run.script)
	if run.fish != nil {
		t, ok = run.fish.arrivalTarget, true
	}
	if !ok || run.entryID != run.script.ID || run.travelQuest != "" || run.activityID != "" ||
		!w.aiActors.adaptiveTraining || e.aiActor.owner != nil || w.Rules.EncounterRate <= 0 || w.game.Battle == nil {
		return false
	}
	j := &arrivalJob{arrivalTarget: t, fish: run.fish}
	run.arrival = j
	if !t.at(e) || e.party != nil || e.bus != nil || e.assistTask != nil || residentHasFreight(e) || !w.arrivalSpace(e, t) ||
		w.encounterBlocked(e) || run.casualtyCost > 0 {
		w.finishResidentScript(e, "到站条件、空位或遇敌限制不符，暂缓采猎", false)
		return true
	}
	if t.item != 0 {
		w.setArrivalMaterials(e, run)
	}
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	run.patrolEncounter = area
	if area == nil || area.ProbMax <= 0 || !w.katanHuntValid(e, run) || !w.arrivalLoadout(e, run) {
		w.finishResidentScript(e, "到站后怪群或战力不合适，暂缓采猎", false)
		return true
	}
	run.protect, run.escapeEncounters, run.catch = false, false, t.pet != ""
	run.catchNames, run.catchLevel = t.pet, 1
	if run.fish != nil {
		run.catchLevel = 0
	}
	run.assistNext = time.Time{}
	run.expires = w.now().Add(4 * time.Minute)
	// Give rare level-one first mounts a longer window, retaining every stop rule.
	if (run.entryID == jiajiaMountHunt || fordMountSource(run.entryID) != "" || heroMountSource(run.entryID) != "") && w.residentFirstMountRoute(e, t) {
		j.firstMount = true
		run.expires = w.now().Add(16 * time.Minute)
	}
	w.recordAIProfile(e.aiActor, "到站采猎", run.script.Title+" · "+j.goal(w))
	return w.stepArrival(e, run)
}

// A ledger outing fills one exact shortage, even at a site with two
// products. Independent trips still collect one of each listed material.
func (w *World) setArrivalMaterials(e *entity, run *residentScriptRun) {
	j := run.arrival
	j.need = 1
	ledger := e.aiActor.resident.workLedger
	if w.residentLedgerMode() == residentLedgerOn && ledger != nil && !ledger.fromPreviousLife(e) {
		for i := range ledger.Blocked {
			b := &ledger.Blocked[i]
			id := b.NeedItem.ID
			if b.Reason != residentBlockItem || !b.filling(w.now()) || b.Filler.Bid.Script != run.entryID ||
				id <= 0 || (id != j.item && id != j.secondItem) {
				continue
			}
			missing := b.NeedCount - w.countItem(e, id)
			if missing > 0 {
				j.item, j.secondItem, j.need = id, 0, missing
				break
			}
		}
	}
	j.before = w.countItem(e, j.item)
	if _, ok := mmHunts[run.entryID]; ok {
		// Reserve the last stone. A booked shortage can require more.
		j.need = max(j.need, 2-j.before)
	}
	if j.secondItem != 0 {
		j.beforeSecond = w.countItem(e, j.secondItem)
	}
}

// Prefer the current pet, then an eligible reserve. If the pet alone
// makes the encounter unsafe, evaluate the unaccompanied player with the
// same native fight estimate. Normal selection resumes after the job.
func (w *World) arrivalLoadout(e *entity, run *residentScriptRun) bool {
	at := aiWaypoint{x: e.x, y: e.y}
	run.battleChosen = true
	if w.residentCaptureTripReady(e, at) || w.mmHarvestReady(e, run.arrival.arrivalTarget) || w.readyResidentCaptureReserve(e, at) {
		return true
	}
	if e.pets.Battle < 0 {
		return false
	}
	probe, bag := *e, *e.pets
	bag.Battle = -1
	probe.pets = &bag
	if !w.residentCaptureTripReady(&probe, at) {
		return false
	}
	e.pets.Battle = -1
	w.petsChanged(e)
	w.recordAIProfile(e.aiActor, "战宠", "战宠在目标区有危险，本轮单人采猎")
	return true
}

func (j *arrivalJob) goal(w *World) string {
	if j.pet != "" {
		if j.fish != nil {
			return fmt.Sprintf("卡坦委托 · 捕捉 Lv.%d–%d %s ×1", j.fish.low, j.fish.high, j.pet)
		}
		return "捕捉 Lv.1 " + j.pet + " ×1"
	}
	name := func(id int) string {
		if def := w.game.Items[id]; def != nil {
			return def.Name
		}
		return fmt.Sprint(id)
	}
	goal := fmt.Sprintf("收集 %s ×%d", name(j.item), max(1, j.need))
	if j.secondItem != 0 {
		goal += "、" + name(j.secondItem) + " ×1"
	}
	return goal
}

// Credit only assigned wild loot that actually entered the bag, never an
// existing stack, a purchase, a ground pickup or a rejected full-bag drop.
func arrivalLootJob(e *entity, area *data.EncountArea) *arrivalJob {
	if area == nil || e.aiActor == nil || e.aiActor.resident == nil {
		return nil
	}
	run := e.aiActor.resident.script
	if run == nil || run.arrival == nil || !run.isPatrolEncounter(area) {
		return nil
	}
	j := run.arrival
	if j.item == 0 || !j.at(e) {
		return nil
	}
	return j
}

func (w *World) arrivalDrop(e *entity, area *data.EncountArea, id int) {
	j := arrivalLootJob(e, area)
	if j == nil {
		return
	}
	if id == j.item {
		j.received++
	}
	if id == j.secondItem {
		j.receivedSecond = true
	}
}

func (j *arrivalJob) done(w *World, e *entity, run *residentScriptRun) bool {
	if j.pet != "" {
		return run.huntCaught
	}
	need := max(1, j.need)
	return j.received >= need && w.countItem(e, j.item)-j.before >= need &&
		(j.secondItem == 0 || j.receivedSecond && w.countItem(e, j.secondItem) > j.beforeSecond)
}

// Keep the normal two-slot departure margin. A ledger job already in
// progress can use the last free slot for its final outstanding drop.
func (w *World) canContinueArrival(e *entity, j *arrivalJob) bool {
	if w.arrivalSpace(e, j.arrivalTarget) {
		return true
	}
	return j.need > 1 && j.received == j.need-1 && w.freeBagSlots(e) == 1 && !w.reserveAdultRiteBag(e) &&
		w.countItem(e, j.item)-j.before == j.need-1
}

func (w *World) stepArrival(e *entity, run *residentScriptRun) bool {
	if s, ok := mmHunts[run.entryID]; ok && e.fight == nil && (!s.ready(w, e) || !s.needsGrowth(e)) {
		w.finishResidentScript(e, "灵石狩猎条件已变化", false)
		return true
	}
	j := run.arrival
	if e.fight != nil {
		return true
	}
	if j.done(w, e, run) {
		w.finishResidentScript(e, "到站目标达成 · "+j.goal(w), true)
		return true
	}
	limit := 12
	if j.firstMount {
		limit = 96
	}
	hp, _ := w.maxHPMP(e)
	switch {
	case !w.now().Before(run.expires) || run.huntBattles >= limit:
		if j.fordMiss != nil && !j.fordCanTry && run.huntAttempts == 0 && run.huntSightings > 0 {
			j.fordMiss.until = w.now().Add(residentScriptFailMemory)
			e.aiActor.resident.fordMiss = j.fordMiss
		}
		w.finishResidentScript(e, "采猎时段结束，未收齐目标", false)
		w.rememberPartialArrival(e, run)
	case !w.katanHuntValid(e, run) || !w.aiActors.adaptiveTraining || e.aiActor.owner != nil || e.party != nil || e.bus != nil || e.assistTask != nil || !j.at(e) ||
		w.game.Battle == nil || w.Rules.EncounterRate <= 0 || !run.isPatrolEncounter(w.game.Battle.AreaAt(e.floor, e.x, e.y)) ||
		w.encounterBlocked(e) || run.casualtyCost > 0 || e.char.HP >= 0 && e.char.HP*4 < hp*3 || !w.canContinueArrival(e, j):
		w.finishResidentScript(e, "停止采猎，检查位置、战力、空位和遇敌条件", false)
	default:
		if h, ok := mmHunts[run.entryID]; ok && h.Item == 19627 && w.stoneCampaignPet(e) != nil && e.aiActor.mmTarget != nil && w.belowEncounterHP(e, 90) {
			care := basicResidentFieldRecovery()
			care.healHP, care.petHP = 90, 90
			if !w.recoverWithAssist(e, care) {
				w.finishResidentScript(e, "火灵石猎场需要补给", false)
			}
			return true
		}
		e.aiActor.goal = fmt.Sprintf("%s · 原地遇敌 %d/%d", j.goal(w), run.huntBattles, limit)
		w.assistStationary(e, &run.assistNext)
	}
	return true
}

// Aggregate by finished outing. The snapshot never contains pet or player names.
type ArrivalStats struct {
	CaptureTrips    int `json:"capture_trips"`
	CaptureBattles  int `json:"capture_battles"`
	Sightings       int `json:"sightings"`
	Attempts        int `json:"attempts"`
	Caught          int `json:"caught"`
	MaterialTrips   int `json:"material_trips"`
	MaterialBattles int `json:"material_battles"`
	Collected       int `json:"collected"`
}

func (s *ArrivalStats) record(run *residentScriptRun, success bool) {
	if run.arrival.pet != "" {
		s.CaptureTrips++
		s.CaptureBattles += run.huntBattles
		s.Sightings += run.huntSightings
		s.Attempts += run.huntAttempts
		if success {
			s.Caught++
		}
	} else {
		s.MaterialTrips++
		s.MaterialBattles += run.huntBattles
		if success {
			s.Collected++
		}
	}
}

func (w *World) residentUsesSharedExecutor(e *entity, p *activities.Script) bool {
	_, fieldJob := arrivalFor(p)
	return !fieldJob && (w.residentSharedAssistProgram(p) || w.residentEquipmentRoute(e, p))
}

// Run the expensive estimate only for a chosen outing, not every candidate
// on every planning tick. Probe a copy so declining never moves the actor.
func (w *World) arrivalDeparture(e *entity, p *activities.Script) string {
	t, ok := arrivalFor(p)
	if s, hunt := mmHunts[p.ID]; hunt && (!s.wanted(w, e) || s.keeper(w) == nil) {
		return "请核对灵石需求、守人和祖母镶嵌条件"
	}
	if !ok || w.Rules.EncounterRate <= 0 {
		return ""
	}
	return w.arrivalTargetDeparture(e, t)
}

func (w *World) arrivalTargetDeparture(e *entity, t arrivalTarget) string {
	if !w.arrivalSpace(e, t) {
		return "空位不足或目标区禁止逃跑"
	}
	if w.game.Battle == nil || e.hasAngelEncounterProtection() {
		return "当前无法遇敌"
	}
	area := w.game.Battle.AreaAt(t.floor, t.x, t.y)
	if area == nil || area.ProbMax <= 0 || w.residentDownBlocked(e, area.Index) {
		return "目标区不可用或近期倒下"
	}
	probe, bag := *e, *e.pets
	probe.floor, probe.x, probe.y, probe.pets = t.floor, t.x, t.y, &bag
	at := aiWaypoint{x: t.x, y: t.y}
	if w.residentCaptureTripReady(&probe, at) {
		return ""
	}
	if bag.Battle >= 0 {
		bag.Battle = -1
		if w.residentCaptureTripReady(&probe, at) {
			return ""
		}
	}
	if w.mmHarvestReady(e, t) {
		return ""
	}
	return "当前战力不适合目标区"
}
