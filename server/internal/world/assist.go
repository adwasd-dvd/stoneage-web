package world

import (
	"strings"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

type fieldAssist struct {
	regularEncounters bool
	waterBreath       bool
	hunt              string
	nextEncounter     time.Time
	fieldRecovery
	encounterRecovery encounterRecoveryState
	petSwap           petSwapState
	stwAttempts       *[PetSlots + 2]stwRecoveryAttempt
	lockedRide        *Pet // Session only. A replacement in the same slot must not inherit it.
	releasedTile      *assistTileWait

	trainingEarlyOffers trainingEarlyOffers
	recoveryPolicy      assistRecoveryPolicy
}

type fieldRecovery struct {
	hpKey, mpKey, spiritKey   string
	healHP, petHP, mp         int
	stwField                  bool
	stwMP                     int
	separateRideHP            bool
	rideHP                    int
	medicine, spirits         bool
	limitMedicineHP           bool
	medicineHP, petMedicineHP int
	pauseBelow, resumeAt      int
}

// STW 1.13 scans legal supplies in slot order. Other policies still score
// the same candidates by amount, waste and cost.
type recoverySelection struct {
	key   string
	first bool
}

type stwRecoveryAttempt struct {
	pet   *Pet
	value int
	until time.Time
}

// Target 0 is owner HP, 1..PetSlots are pet HP, the final entry is owner
// MP. Changing medicine or casting a spirit does not reset the target's
// delay. A different pre-action reading or replacement pet does.
func (w *World) allowStwRecovery(e *entity, pet *Pet, target, value int) bool {
	now := w.now()
	if e.assist.stwAttempts == nil {
		e.assist.stwAttempts = new([PetSlots + 2]stwRecoveryAttempt)
	}
	last := &e.assist.stwAttempts[target]
	if last.pet == pet && last.value == value && now.Before(last.until) {
		return false
	}
	*last = stwRecoveryAttempt{pet, value, now.Add(2 * time.Second)}
	return true
}

// stopStationary also runs on every step, map change and task start, which end
// the deadline a blocked walk keeps after its wait is released.
func (a *fieldAssist) stopStationary() {
	a.releasedTile = nil
	if a.hunt == "stationary" {
		a.hunt = ""
		a.nextEncounter = time.Time{}
	}
}

// ConfigureAssist keeps the in-world API used by existing callers. Network
// messages also carry the originating Client, so an old session cannot change
// a replacement entity's policy.
func (w *World) ConfigureAssist(charID int, config proto.AssistConfig) {
	w.ConfigureAssistFrom(charID, nil, config)
}

func (w *World) ConfigureAssistFrom(charID int, client Client, config proto.AssistConfig) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil || client != nil && e.client != client {
			return
		}
		p := &e.assist.recoveryPolicy
		id := config.RecoveryPolicyID
		if !p.accept(id) {
			w.invalidateAssistRecoveryPolicy(e)
			if len(id) > maxRecoveryPolicyIDLength {
				id = ""
			}
			e.client.Send(&proto.AssistConfigApplied{RecoveryPolicyID: id, Reason: string(assistReasonRecoveryPolicy)})
			return
		}
		if id != "" {
			defer func() {
				if p.waiting() {
					w.invalidateAssistRecoveryPolicy(e)
				}
			}()
		}
		w.applyAssistConfig(e, config)
		if id != "" {
			p.applied = id
			e.client.Send(&proto.AssistConfigApplied{RecoveryPolicyID: id, Applied: true})
		}
	})
}

func (w *World) applyAssistConfig(e *entity, config proto.AssistConfig) {
	a := &e.assist
	a.regularEncounters = config.RegularEncounters
	a.waterBreath = config.WaterBreath
	w.useWaterBreathAssist(e)
	oldRecovery := a.fieldRecovery
	a.fieldRecovery = fieldRecovery{
		healHP: max(0, min(95, config.HealHP)), petHP: max(0, min(95, config.PetHP)),
		stwField: config.StwField, stwMP: max(0, min(100, config.StwMP)),
		separateRideHP: config.SeparateRideHP, rideHP: max(0, min(95, config.RideHP)),
		mp: max(0, min(95, config.KeepMP)), medicine: config.Medicine || config.FieldHPKey != "" || config.FieldMPKey != "", spirits: config.Spirits || config.FieldSpiritKey != "",
		hpKey: config.FieldHPKey, mpKey: config.FieldMPKey, spiritKey: config.FieldSpiritKey,
	}
	if !a.stwField {
		a.stwAttempts = nil
	}
	// Limited use has its own opt-in and keys. Older servers ignore all
	// five fields instead of consuming supplies without a medicine limit.
	if config.LimitMedicineHP {
		a.medicine, a.limitMedicineHP = true, true
		a.medicineHP = max(0, min(95, config.MedicineHP))
		a.petMedicineHP = max(0, min(95, config.PetMedicineHP))
		a.hpKey, a.mpKey = config.LimitedHPKey, config.LimitedMPKey
	}
	a.fieldRecovery.setEncounterThresholds(config.PauseEncounterHP, config.ResumeEncounterHP)
	a.petSwap.petSwapPolicy = petSwapPolicyFrom(config)
	if a.pauseBelow == 0 {
		if a.encounterRecovery.paused {
			a.encounterRecovery.paused = false
			w.reportEncounterRecovery(e, &a.encounterRecovery, false)
		}
		a.encounterRecovery = encounterRecoveryState{}
	}
	recoveryChanged := oldRecovery != a.fieldRecovery
	if recoveryChanged || config.RecoveryPolicyID != "" {
		a.trainingEarlyOffers = trainingEarlyOffers{}
	}
	// Only automatic training vitals holds can be superseded by a
	// player's threshold change. Never release a manual or payment hold.
	if task := e.assistTask; task != nil && task.training != nil && e.aiActor == nil {
		if recoveryChanged || config.RecoveryPolicyID != "" {
			// The consent was for the previous selections, not newly enabled supplies.
			task.training.earlyFieldRecovery = false
		}
		c := task.resume
		thresholdChanged := (c.petHP > 0 || c.rideHP > 0 || c.charHP > 0) &&
			(oldRecovery.pauseBelow != a.pauseBelow || c.charHP > 0 && oldRecovery.healHP != a.healHP ||
				c.petHP > 0 && oldRecovery.petHP != a.petHP || c.rideHP > 0 && oldRecovery.mountThreshold() != a.mountThreshold())
		if task.state == "paused" && !task.recoveryPolicyHold && (c.trainingFieldConflict && recoveryChanged || thresholdChanged) {
			if a.pauseBelow > 0 {
				threshold := a.pauseBelow
				if c.trainingFieldConflict && a.encounterRecovery.paused {
					threshold = a.resumeAt // do not lose an engaged explicit resume line
				}
				a.encounterRecovery.pauseTrigger = w.encounterHPReason(e, threshold)
				a.encounterRecovery.paused = a.encounterRecovery.pauseTrigger != ""
			}
			w.resumePlayerAssistTask(e, task, "按新的体力设置重新检查练级条件")
		}
	}
	if config.Hunt == a.hunt {
		return
	}
	if config.Hunt == "stationary" {
		var reason string
		switch {
		case w.game.Battle == nil || w.Rules.EncounterRate <= 0:
			reason = "此线路未开启野怪遇敌"
		case e.party != nil && e.party.slots[0] != e:
			reason = "组队时只有队长可以原地遇敌"
		default:
			if area := w.game.Battle.AreaAt(e.floor, e.x, e.y); area == nil || area.ProbMax <= 0 {
				reason = "这里没有野怪，请先到遇敌区域"
			}
		}
		if reason != "" {
			a.hunt = ""
			e.client.Send(&proto.AssistHuntState{Reason: reason})
			return
		}
	}
	switch config.Hunt {
	case "stationary", "patrol":
		a.hunt = config.Hunt
		a.nextEncounter = w.now().Add(10 * time.Second)
	default:
		a.hunt = ""
	}
}

func (w *World) assistReducesWild(e *entity) bool {
	if e.party != nil && e.party.slots[0] != nil {
		e = e.party.slots[0]
	}
	if e.kind != "player" || e.assist.regularEncounters || e.stay || e.assist.hunt != "" || noEnemyFloor(e.floor) {
		return false
	}
	if a := e.aiActor; a != nil && a.resident != nil {
		r := a.resident
		// The supervised Dana trainee is at its practice site. Do not
		// apply the travel-only encounter reduction to the training walk.
		if r.activity == activityPetPractice && r.script == nil && e.assistTask == nil && !r.returning && a.owner == nil && e.party == nil && e.pets != nil {
			if m := r.practicePet; m != nil && m.LimitLevel >= 65 && w.petAt(e, e.pets.Battle) == m && fordTraining(e, m) {
				return false
			}
		}
		return a.goal != "train" && (r.script == nil || !r.script.walk && !r.script.fast && !r.script.catch && !r.script.regularEncounters)
	}
	return true
}

func (w *World) assistStationary(e *entity, next *time.Time) {
	if e.assistRecoveryPolicyHeld() {
		return
	}
	now := w.now()
	if next.IsZero() {
		*next = now.Add(10 * time.Second)
		return
	}
	if now.Before(*next) || e.busy() || e.window != nil || e.party != nil && e.party.slots[0] != e || w.battleScreenOpen(e) ||
		w.game.Battle == nil || w.Rules.EncounterRate <= 0 || w.encounterBlocked(e) {
		return
	}
	*next = now.Add(10 * time.Second)
	if area := w.game.Battle.AreaAt(e.floor, e.x, e.y); area != nil && area.ProbMax > 0 && w.randEnemyPass(e) {
		w.startWildBattle(e, area, wildEncounterStationary)
		if t := e.activeSTWTrial(); t != nil && t.key.route != nil && e.fight != nil {
			t.battleID = e.fight.room.no
		}
	}
}

func (w *World) tickAssistRecovery(e *entity) bool {
	if !e.assistRecoveryPolicyHeld() && (w.useWaterBreathAssist(e) || w.tickAssistPetSwap(e)) {
		return true
	}
	return w.tickFieldRecovery(e)
}

func (w *World) tickFieldRecovery(e *entity) bool {
	held := e.assistRecoveryPolicyHeld()
	if !held {
		w.checkSTWTrial(e)
	}
	policy, state := e.fieldRecoveryPolicy()
	switch {
	case policy.pauseBelow <= 0:
		state.paused = false
	case state.paused:
		state.paused = w.belowEncounterHP(e, policy.resumeAt)
	default:
		state.pauseTrigger = w.encounterHPReason(e, policy.pauseBelow)
		state.paused = state.pauseTrigger != ""
		if t := e.activeSTWTrial(); t != nil && state.paused {
			reason := stwOwner
			if state.pauseTrigger == assistReasonPetHP {
				reason = stwRidePet
				if pet := t.pair.battle; pet != nil && pet.HP*100 < policy.pauseBelow*w.petMaxHP(pet) {
					reason = stwBattlePet
				}
			}
			if t.key.role == reason {
				t.result.pauses++
			} else {
				t.result.otherPauses++
			}
		}
	}
	if !state.paused {
		state.pauseTrigger = ""
	}
	// Keep the last applied encounter guard while waiting for a new
	// policy, without performing care or releasing a held training task.
	if held {
		w.reportEncounterRecovery(e, state, false)
		return false
	}
	if state.paused {
		policy = encounterCareGoals(policy, e.aiActor == nil && policy.stwField && e.assistTask != nil &&
			e.assistTask.training != nil && e.assistTask.training.destination.campaign)
	}
	// A training pause has hysteresis. Continue enabled care to the
	// requested resume line without changing the saved trigger or turning
	// on a disabled role. Keep a mount-only pause bound to the ride slot.
	if task := e.assistTask; task != nil && task.state == "paused" && !w.heldPetChanged(e, task.resume) &&
		(task.resume.lineup == nil || *task.resume.lineup == w.selectedTrainingPair(e)) {
		rideHP := policy.mountThreshold()
		if policy.healHP > 0 {
			policy.healHP = max(policy.healHP, task.resume.charHP)
		}
		battleGoal, rideGoal := task.resume.petHP, task.resume.rideHP
		if e.pets.Battle == e.pets.Ride {
			battleGoal = max(battleGoal, rideGoal)
			rideGoal = battleGoal
		}
		if policy.petHP > 0 {
			policy.petHP = max(policy.petHP, battleGoal)
		}
		policy.separateRideHP = true
		policy.rideHP = rideHP
		if rideHP > 0 {
			policy.rideHP = max(rideHP, rideGoal)
		}
	}
	healed := w.recoverWithAssist(e, policy)
	w.reportEncounterRecovery(e, state, healed)
	return healed
}

// Quick and stay encounters can turn around faster than the five-second player
// clock. Keep configured field recovery moving between battles, including for
// residents that are not currently running a player-assist task.
func (w *World) tickConfiguredFieldRecovery() {
	for _, e := range w.players {
		w.resumeLockedRide(e)
		if task := e.assistTask; task != nil && task.state == "running" {
			continue
		}
		w.tickAssistRecovery(e)
	}
}

func (w *World) recoverBeforeWildEncounter(e *entity) bool {
	// A walk can roll another encounter before the next assist tick.
	w.resumeLockedRide(e)
	recovered := w.tickAssistRecovery(e)
	_, state := e.fieldRecoveryPolicy()
	return recovered || state.paused
}

func (a fieldRecovery) mountThreshold() int {
	if a.separateRideHP {
		return a.rideHP
	}
	return a.petHP
}

func (a fieldRecovery) needsHP(hp, maxHP, threshold int) bool {
	if hp <= 0 || hp >= maxHP {
		return false
	}
	return hp*100 < threshold*maxHP || a.stwField && hp*100 == threshold*maxHP
}

// STW #131 checks the displayed label in addition to the game's field
// usability and effect checks. Explicit supply choices bypass this filter.
func (w *World) stwFieldMedicine(it *Item, def *data.ItemDef, health bool) bool {
	name := w.itemName(it)
	if !health { // 40FE15..40FE76
		return name == "气力回复药" || name == "阿布的水" || strings.Contains(name, "气力肉")
	}
	// 40FC89..40FCD2 and 41004C..410095 use the same test for owner and pets.
	memo := it.Memo
	if memo == "" {
		memo = def.Memo
	}
	return strings.Contains(memo, "耐久力") && !strings.Contains(name, "阿布的水")
}

func (w *World) recoverWithAssist(e *entity, a fieldRecovery) bool {
	if (!a.medicine && !a.spirits) || e.busy() || e.window != nil {
		return false
	}
	maxHP, maxMP := w.maxHPMP(e)
	healOwner := func() bool {
		return a.needsHP(e.char.HP, maxHP, a.healHP) &&
			w.assistHealTarget(e, a, nil, 0, maxHP, e.char.HP)
	}
	// STW checks absolute MP, owner, battle pet, mount. The default still
	// checks both pets before the owner and percentage MP last.
	if a.stwField {
		if e.aiActor == nil && e.toxicated {
			// useRecoveryField rejects owner doses but permits pet doses.
			// magicUseField would spend the poisoned caster's MP without healing.
			a.spirits = false
		} else if w.assistRecoverMP(e, a, maxMP) || healOwner() {
			return true
		}
	}
	rideHP := a.mountThreshold()
	battle, ride := e.pets.Battle, e.pets.Ride
	if battle == ride {
		a.petHP = max(a.petHP, rideHP)
		ride = -1
	}
	for _, role := range [...]struct{ slot, threshold int }{{battle, a.petHP}, {ride, rideHP}} {
		slot := role.slot
		if slot < 0 || role.threshold <= 0 {
			continue
		}
		p := w.petAt(e, slot)
		if p == nil || p.Away || p.HP <= 0 {
			continue
		}
		maxHP := w.petMaxHP(p)
		if a.needsHP(p.HP, maxHP, role.threshold) && w.assistHealTarget(e, a, p, slot+1, maxHP, p.HP) {
			return true
		}
	}
	return !a.stwField && (healOwner() || w.assistRecoverMP(e, a, maxMP))
}

func (w *World) assistMPSlot(e *entity, a fieldRecovery, maxMP int) int {
	// Even a pure MP item clamps zero HP to one in useRecoveryField.
	// With limits enabled, mixed items must pass the HP selection above,
	// including the recovery threshold and the player's exact HP choice.
	if !a.medicine || a.limitMedicineHP && e.char.HP == 0 {
		return -1
	}
	if a.stwField {
		if e.char.MP >= min(a.stwMP, maxMP) || e.char.HP == 0 {
			return -1
		}
	} else if e.char.MP*100 >= a.mp*maxMP {
		return -1
	}
	return w.pickRecoverySlot(e, false, false, maxMP-e.char.MP, recoverySelection{a.mpKey, a.stwField}, a.limitMedicineHP)
}

func (w *World) assistRecoverMP(e *entity, a fieldRecovery, maxMP int) bool {
	slot := w.assistMPSlot(e, a, maxMP)
	if slot < 0 || a.stwField && !w.allowStwRecovery(e, nil, PetSlots+1, e.char.MP) {
		return false
	}
	w.useAssistMedicine(e, slot, nil)
	return true
}

func (w *World) assistHealingSlot(e *entity, a fieldRecovery, pet *Pet, maxHP, hp int) int {
	missing := maxHP - hp
	spirit := func() int {
		if !a.spirits {
			return -1
		}
		reserve := 0
		if a.mp > 0 {
			_, maxMP := w.maxHPMP(e)
			reserve = a.mp * maxMP / 100
		}
		slot, _, _ := w.pickHealingSpirit(e, missing, max(0, e.char.MP-reserve), false, pet != nil, false, recoverySelection{a.spiritKey, a.stwField})
		return slot
	}
	// Encounter and training holds may raise recovery goals but cannot
	// authorize using a potion above the player's explicit limit.
	medicine := func() int {
		limit := a.medicineHP
		if pet != nil {
			limit = a.petMedicineHP
		}
		if !a.medicine || a.limitMedicineHP && hp*100 >= limit*maxHP {
			return -1
		}
		return w.pickRecoverySlot(e, true, false, missing, recoverySelection{a.hpKey, a.stwField}, false)
	}
	first, second := spirit, medicine
	if a.stwField {
		first, second = medicine, spirit
	}
	slot := first()
	if slot < 0 {
		slot = second()
	}
	return slot
}

func (w *World) assistHealTarget(e *entity, a fieldRecovery, pet *Pet, target, maxHP, hp int) bool {
	slot := w.assistHealingSlot(e, a, pet, maxHP, hp)
	if slot < 0 || a.stwField && !w.allowStwRecovery(e, pet, target, hp) {
		return false
	}
	// Observe the selected native action without changing its operation. A
	// different owner supply after battle is not a comparable baseline.
	if t := e.activeSTWTrial(); t != nil && t.key.route != nil && pet == nil {
		if method, ok := w.dailySTWMethodAt(e, slot); !ok || method != t.key.daily.method {
			w.cancelSTWTrial(e, "原生恢复手段已变，本次不作复验证据")
		}
	}
	before := e.char.MP
	if slot < data.EquipSlots {
		w.magicUseField(e, slot, target)
		if t := e.activeSTWTrial(); t != nil {
			t.result.mp += max(0, before-e.char.MP)
		}
	} else {
		w.useAssistMedicine(e, slot, pet)
	}
	if t := e.activeSTWTrial(); t != nil && t.key.route != nil && pet == nil && (e.char.HP < 0 || e.char.HP > hp) {
		t.dailyHealed = true
	}
	_, state := e.fieldRecoveryPolicy()
	if t := e.activeSTWTrial(); t != nil && pet == t.subject() && hp*100 > *t.key.role.threshold(&t.key.base)*maxHP && !state.paused {
		if pet == nil && (e.char.HP < 0 || e.char.HP > hp) || pet != nil && pet.HP > hp {
			t.earlyHeal = true
		}
	}
	return true
}

func (w *World) assistPetVitals(e *entity, slot int) *proto.AssistPetVitals {
	if p := w.petAt(e, slot); p != nil && !p.Away {
		return &proto.AssistPetVitals{Name: p.displayName(), Level: p.Level, HP: p.HP, MaxHp: w.petMaxHP(p)}
	}
	return nil
}
