package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// Only the already-selected local encounter segment is eligible, not the
// paid sea approach. The shared executor remains the sole owner of the task.
const dailySTWSampleLimit = 3 * time.Minute

func (w *World) dailySTWReady(e *entity, task *playerAssistTask) bool {
	if !isResident(e) || e.aiActor.owner != nil || e.party != nil || e.bus != nil || e.toxicated ||
		e.inv == nil || e.pets == nil || e.char.Pig > 0 || e.char.HP == 0 || e.window != nil || e.assistRecoveryPolicyHeld() ||
		e.assist.fieldRecovery != (fieldRecovery{}) || task == nil || task != e.assistTask ||
		task.state != "running" || task.training == nil || !task.training.dailySTWEligible {
		return false
	}
	r := e.aiActor.resident
	if r.script != nil || r.returning || r.sharedAssist == nil || r.sharedAssist.closed ||
		r.sharedAssist.entity != e || r.sharedAssist.task != task || r.sharedAssist.id != fordeSouthTrainingRoute {
		return false
	}
	t := task.training
	d := t.destination
	route := d.script
	const floor, encounter = 300, 306
	at := activities.Point{264, 417}
	if route == nil || route.ID != fordeSouthTrainingRoute || route.Approach != "giiru-sea" || d.campaign || d.program != nil ||
		route.Destination != (activities.RouteDestination{Floor: floor, At: at, Encounter: encounter}) ||
		d.floor != floor || (activities.Point{d.anchor.x, d.anchor.y}) != at || e.floor != floor || t.area != encounter ||
		t.goal == nil || !t.goal.armed || t.goal.spent != 0 || task.residentFieldRecovery.pauseBelow <= 0 || w.game.Battle == nil {
		return false
	}
	// The named sea approach stays in the route. The non-strict executor can
	// arm the goal at the destination with the initial -1 cursor, or retain
	// the local walk cursor. Neither is evidence of arrival on its own.
	i := len(route.Steps) - 1
	if i < 1 || t.strictOrder || t.step != -1 && t.step != i {
		return false
	}
	entry, tail := route.Steps[i-1], route.Steps[i]
	if entry.Action != activities.RouteWarp || entry.Floor != 5000 || entry.To != floor ||
		tail.Action != activities.RouteWalk || tail.Floor != floor || tail.At != at || tail.To != 0 || tail.Item != 0 {
		return false
	}
	for _, step := range route.Steps[:i] {
		if step.Floor == floor {
			return false // there is not a unique local tail
		}
	}
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	return area != nil && area.Index == encounter && area.ProbMax > 0
}

func (w *World) dailySTWStillValid(e *entity, task *playerAssistTask, s *stwTrial) bool {
	if !w.dailySTWReady(e, task) {
		return false
	}
	t, now := task.training, w.now()
	return (assistRoutePoint{e.floor, e.x, e.y}) == s.key.at && t.step == s.step &&
		t.destination.script == s.key.route && task.residentFieldRecovery == s.key.base &&
		w.dailySTWPower(e, w.selectedTrainingPair(e)) == s.key.daily.power &&
		now.Before(s.until) && (s.reference == nil || now.Before(s.reference.until))
}

// A daily report describes the same native decision, not a byte-identical bag
// or current HP/MP. Script comparisons keep their original exact key.
type dailySTWContext struct {
	step, gain, petBelow             int
	power                            dailySTWPower
	method                           dailySTWMethod
	mpLow, combatMPLow, combatMPHigh bool
	petBand                          [2]uint8
}

type dailySTWPower struct {
	owner      workStats
	profession [2]int
	weapon     *data.ItemDef
	pets       [2]residentCombatStats
}

func (w *World) dailySTWPower(e *entity, pair trainingPair) dailySTWPower {
	p := dailySTWPower{owner: w.stats(e), profession: [2]int{e.char.Profession, e.char.ProfessionLevel}, weapon: w.weapon(e)}
	for i, pet := range []*Pet{pair.battle, pair.ride} {
		if pet != nil {
			p.pets[i] = w.residentPetCombatStats(pet)
		}
	}
	return p
}

type dailySTWMethod struct {
	item, spirit, doses, mp int
	effect                  string
}

// Resolve the native selection with the current reserve, explicit limits and
// actual item/gear. Do not substitute a different or a quest dose.
func (w *World) dailySTWMethod(e *entity, policy fieldRecovery, maxHP int) (dailySTWMethod, bool) {
	slot := w.assistHealingSlot(e, policy, nil, maxHP, e.char.HP)
	if slot < 0 {
		return dailySTWMethod{}, false
	}
	return w.dailySTWMethodAt(e, slot)
}

func (w *World) dailySTWMethodAt(e *entity, slot int) (dailySTWMethod, bool) {
	if slot < data.EquipSlots {
		magic, mp := w.equipMagic(e, slot)
		if !recoverySpirit(magic) || magic.Field == 1 || data.Atoi(strings.Fields(magic.Option + " 0")[0]) <= 0 || mp < 0 {
			return dailySTWMethod{}, false
		}
		return dailySTWMethod{item: e.inv[slot].ID, spirit: magic.Idx, mp: mp, effect: magic.Option}, true
	}
	it := e.inv[slot]
	d := w.itemDef(it)
	if d == nil || it.QuestReward || d.DropAtLogout || d.VanishDrop || d.Field == 1 ||
		(e.char.Trans == 0 && e.char.Level < d.Level) || d.Target != 1 ||
		(d.Type != data.ItemOther && d.Type != data.ItemDish) || !(d.ID >= 1500 && d.ID <= 1507 || residentMeat(d)) || !w.stwFieldMedicine(it, d, true) {
		return dailySTWMethod{}, false
	}
	kind, n := battle.ItemRecovery(d.Argument)
	return dailySTWMethod{item: it.ID, doses: 1, effect: d.Argument}, kind == "hp" && n > 0
}

func (w *World) newDailySTWSample(e *entity, task *playerAssistTask) *stwTrial {
	t, policy := task.training, task.residentFieldRecovery
	maxHP, maxMP := w.maxHPMP(e)
	// Only the existing five-point owner action band, never a new threshold.
	if policy.healHP <= 0 || policy.healHP > 90 || e.char.HP*100 <= policy.healHP*maxHP ||
		!policy.needsHP(e.char.HP, maxHP, policy.healHP+5) {
		return nil
	}
	method, ok := w.dailySTWMethod(e, policy, maxHP)
	if !ok {
		return nil
	}
	s := w.newSTWSample(e, policy, stwOwner)
	if s == nil {
		return nil
	}
	k := &s.key
	k.route, k.at = t.destination.script, assistRoutePoint{e.floor, e.x, e.y}
	k.hp, k.mp, k.supplies = 0, 0, "" // raw values vary inside the native action bands
	k.daily = dailySTWContext{step: t.step, gain: t.goal.cond.Gain, petBelow: t.goal.cond.PetBelowChar,
		power: w.dailySTWPower(e, s.pair), method: method, combatMPLow: e.char.MP*5 < maxMP*2, combatMPHigh: e.char.MP*5 > maxMP*3,
		mpLow: e.char.MP*100 < policy.mp*maxMP}
	if policy.stwField {
		k.daily.mpLow = e.char.MP < min(policy.stwMP, maxMP)
	}
	lines := [2]int{policy.petHP, policy.mountThreshold()}
	if s.pair.battle != nil && s.pair.battle == s.pair.ride {
		lines[0], lines[1] = max(lines[0], lines[1]), max(lines[0], lines[1])
	}
	for i, pet := range []*Pet{s.pair.battle, s.pair.ride} {
		if pet == nil {
			continue
		}
		mh := w.petMaxHP(pet)
		k.pets[i].hp = 0
		for bit, inBand := range [...]bool{policy.needsHP(pet.HP, mh, lines[i]), pet.HP*100 < policy.pauseBelow*mh,
			pet.HP*100 < policy.resumeAt*mh, pet.HP*2 < mh} {
			if inBand {
				k.daily.petBand[i] |= 1 << bit
			}
		}
	}
	s.step, s.until = t.step, w.now().Add(dailySTWSampleLimit)
	return s
}

func (w *World) dailySTWReportFor(e *entity, s *stwTrial) *stwReport {
	now := w.now()
	for i := range w.aiActors.stwReports {
		r := &w.aiActors.stwReports[i]
		if r.author == e.aiActor.key && r.key == s.key && now.Before(r.until) {
			return r
		}
	}
	return nil
}

func (m dailySTWMethod) affordable(r stwResult) bool { return m.doses <= r.items && m.mp <= r.mp }

// A report can rank earlier care only; the running resident must still make
// one current choice. Proof of an improvement is not standing consent.
func (w *World) chooseDailySTW(e *entity, task *playerAssistTask, s *stwTrial, report *stwReport) bool {
	if report.verified {
		if !report.dailyOutcome.improves(report.baseline) || !s.key.daily.method.affordable(report.dailyOutcome) {
			return false
		}
		s.mode = "本人报告参考"
	} else {
		if report.tried || report.baseline.pauses == 0 {
			return false
		}
		s.mode = "本人试调"
	}
	if task.training.dailySTWUsed || !s.key.daily.method.affordable(report.baseline) ||
		!w.dailySTWStillValid(e, task, s) || !w.allowStwRecovery(e, nil, 0, e.char.HP) {
		return false
	}
	ref := *report
	s.reference = &ref
	report.tried = true
	task.training.dailySTWUsed = true // consume the attempt before the native call
	return true
}

// Run just before the native stationary encounter, after normal recovery has
// had its turn. Returning true only defers the encounter for the native dose
// or cast: it never rewinds the route, replaces the task, or moves a threshold.
func (w *World) stepDailySTW(e *entity, task *playerAssistTask, area *data.EncountArea) bool {
	t := task.training
	if !t.dailySTWEligible {
		return false
	}
	if t.dailySTW != nil {
		if !w.dailySTWStillValid(e, task, t.dailySTW) {
			w.cancelSTWTrial(e, "原练习或恢复条件已变")
			return false
		}
		w.checkSTWTrial(e)
		if s := t.dailySTW; s != nil && s.result.battles == 1 && !e.busy() && !w.battleScreenOpen(e) {
			s.result.elapsed = w.now().Sub(s.start)
			threshold := s.key.base.healHP
			if s.reference != nil {
				threshold += 5
			}
			// Only an ordinary sample that actually needed recovery is a
			// useful comparison; a quiet fight must not shadow it for 30 min.
			if s.reference != nil || s.dailyHealed && s.result.pauses > 0 && (s.result.items > 0 || s.result.mp > 0) {
				w.recordAIProfile(e.aiActor, "STW 日常原步交回", fordeSouthTrainingRoute+" · "+w.reportSTWSample(e, s, s.result, !task.encounterRecovery.paused, threshold))
			}
			t.dailySTW = nil
		}
		return false
	}
	if t.dailySTWUsed || t.next.IsZero() || w.now().Before(t.next) || !w.dailySTWReady(e, task) || e.aiActor.key == "" || e.busy() || w.battleScreenOpen(e) ||
		w.encounterBlocked(e) || e.hasAngelEncounterProtection() || e.eqRand > 0 || w.Rules.EncounterRate <= 0 || task.encounterRecovery.paused ||
		!w.residentTrainingSpotAllowed(e, area) {
		return false
	}
	s := w.newDailySTWSample(e, task)
	if s == nil {
		return false
	}
	if report := w.dailySTWReportFor(e, s); report != nil {
		if report.verified && report.dailyOutcome.improves(report.baseline) {
			w.recordAIProfile(e.aiActor, "STW 日常读取本人报告", fordeSouthTrainingRoute)
		}
		if !w.chooseDailySTW(e, task, s, report) {
			return false
		}
	} else {
		t.dailySTW = s
		return false // ordinary baseline never spends the task's early attempt
	}
	t.dailySTW = s
	policy, maxHP := task.residentFieldRecovery, s.key.maxHP
	hp, beforeMP := e.char.HP, e.char.MP
	var spirit *data.Magic
	if slot := w.assistHealingSlot(e, policy, nil, maxHP, hp); slot >= 0 && slot < data.EquipSlots {
		spirit, _ = w.equipMagic(e, slot)
	}
	w.recordAIProfile(e.aiActor, "STW 日常本人一次选择", fmt.Sprintf("%s · %s · 原步 %d", fordeSouthTrainingRoute, s.mode, s.step))
	w.assistHealTarget(e, policy, nil, 0, maxHP, hp)
	if !s.earlyHeal {
		w.cancelSTWTrial(e, "原生恢复未改善耐久")
	} else if spirit != nil {
		w.recordResidentSpiritUse(e, spirit, beforeMP-e.char.MP, "日常 STW 试调")
	}
	return true
}

// Settlement proves the actual win and owner XP, not a command or an
// estimated award. The next safe stationary tick marks handback.
func (w *World) recordDailySTWBattle(e *entity, ft *fight, outcome string, xp int) {
	task := e.assistTask
	if task == nil || task.training == nil || task.training.dailySTW == nil {
		return
	}
	w.checkSTWTrial(e)
	s := task.training.dailySTW
	if s == nil {
		return
	}
	room := ft.room
	if s.battleID == 0 || room.no != s.battleID || s.result.battles != 0 || outcome != "win" || room.pvp || room.npc != nil || room.charaLost || ft.b.DuelPointBattle ||
		room.onEnd != nil || len(room.members) != 1 || room.members[0] != e || room.practiceArea == nil ||
		room.practiceArea.Floor != e.floor || room.practiceArea.Index != task.training.area || xp <= 0 {
		w.cancelSTWTrial(e, "缺少同一原步的单人野战经验")
		return
	}
	s.result.battles, s.result.xp = 1, xp
}
