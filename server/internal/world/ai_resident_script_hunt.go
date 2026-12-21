package world

import (
	"cmp"
	"math/rand/v2"
	"slices"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

var residentCaptureScript = activities.Script{
	ID: "native-local-baby-capture", Title: "寻找并捕获附近的 1 级宠物",
	Purpose:  "沿可走的原生路前往核实的遇敌区，寻找指定宠物，实际捕获后结束。",
	Category: "抓宠", RunMinutes: 4, Code: [][]string{{"hunt_baby"}},
}

type residentDeferredHunt struct {
	Floor, OriginArea, TargetArea int
	Name                          string
	Build                         residentTrainingLoadout
	PlayerHP, PetHP, MountHP      int
	Until                         time.Time
}

const goldCaptureScriptID = "assa-e52e9359865f"

func residentCaptureMinimumSlots(r *aiResident) int {
	if r.script != nil && r.script.entryID == residentCaptureScript.ID {
		return 1
	}
	return 2
}

// Only selection and capture of the scripted target may use the final
// slot. An accepted commission can coexist with this run.
func residentDirectedCaptureMinimumSlots(r *aiResident) int {
	if run := r.script; run != nil && run.entryID == goldCaptureScriptID &&
		run.catch && run.catchNames == "斑尼迪克" && run.catchLevel == 1 {
		return 1
	}
	return residentCaptureMinimumSlots(r)
}

func (w *World) residentCaptureScriptReady(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	return w.aiActors.scripts[residentCaptureScript.ID] != nil && !e.busy() &&
		e.aiActor.owner == nil && e.bus == nil && r.script == nil && r.sharedAssist == nil && e.assistTask == nil &&
		r.practicePet == nil &&
		!residentHasFreight(e) && w.aiActors.activeScriptTrials < 6 && !now.Before(r.nextScriptTrial) &&
		(r.lastScript != residentCaptureScript.ID || !now.Before(r.lastScriptUntil))
}

func (w *World) startResidentCaptureScript(e *entity) bool {
	_, ok := w.startResidentCapture(e, true)
	return ok
}

// startResidentCapture starts a Lv.1 capture and names its target. With
// shared set and goal segments on, it runs as the shared capture task and
// r.script stays nil; otherwise it is the resident capture script. A capture
// stop on a training route needs the script, for its stay deadline and the
// route it returns to, so it passes shared false.
func (w *World) startResidentCapture(e *entity, shared bool) (string, bool) {
	if !w.residentCaptureScriptReady(e) {
		return "", false
	}
	anchor, name := w.residentBabyHuntOffer(e, 1)
	if name == "" {
		return "", false
	}
	r := e.aiActor.resident
	build := w.residentCaptureSnapshot(e, anchor, name)
	previous := r.deferredHunt
	waiting := previous != nil && w.now().Before(previous.Until) && !build.improvesOn(*previous)
	if (waiting || !w.residentCaptureTripReady(e, anchor)) && !w.readyResidentCaptureReserve(e, anchor) {
		r.nextBabyHunt = w.now().Add(45 * time.Second)
		if !waiting {
			r.deferredHunt = &build
			w.recordAIProfile(e.aiActor, "抓宠改期", name+" · 当前出战配置应付不了沿途或目标区，等实际补强后重新比较")
			w.saveAIActor(e)
		}
		return "", false
	}
	if previous != nil && previous.Floor == e.floor && previous.TargetArea == build.TargetArea && previous.Name == name {
		r.deferredHunt = nil
		w.recordAIProfile(e.aiActor, "抓宠重试", name+" · 当前配置已通过沿途和目标区战力评估")
	}
	if shared && w.startResidentGoalCapture(e, anchor, name) {
		return name, true
	}
	w.pauseResidentTraining(e)
	w.startResidentScript(e, &residentCaptureScript)
	run := r.script
	run.huntAnchor, run.catchNames, run.catchLevel, run.catch = anchor, name, 1, true
	run.battleChosen = true
	w.recordAIProfile(e.aiActor, "抓宠计划", "寻找 Lv.1 "+name)
	return name, true
}

func (w *World) residentCaptureSnapshot(e *entity, anchor aiWaypoint, name string) residentDeferredHunt {
	snapshot := residentDeferredHunt{Floor: e.floor, OriginArea: -1, TargetArea: -1, Name: name,
		Build: w.residentTrainingLoadout(e), Until: w.now().Add(35 * time.Minute)}
	playerHP, _ := w.maxHPMP(e)
	snapshot.PlayerHP = e.char.HP
	if snapshot.PlayerHP < 0 {
		snapshot.PlayerHP = playerHP
	}
	if pet := w.petAt(e, e.pets.Battle); pet != nil {
		snapshot.PetHP = pet.HP
	}
	if mount := w.mount(e); mount != nil {
		snapshot.MountHP = mount.HP
	}
	if area := w.game.Battle.AreaAt(e.floor, e.x, e.y); area != nil {
		snapshot.OriginArea = area.Index
	}
	if area := w.game.Battle.AreaAt(e.floor, anchor.x, anchor.y); area != nil {
		snapshot.TargetArea = area.Index
	}
	return snapshot
}

func (h residentDeferredHunt) improvesOn(old residentDeferredHunt) bool {
	return h.Floor != old.Floor || h.OriginArea != old.OriginArea || h.TargetArea != old.TargetArea || h.Name != old.Name ||
		h.Build.improvesOn(old.Build) || h.PlayerHP >= old.PlayerHP+max(15, old.PlayerHP/8) ||
		h.PetHP >= old.PetHP+max(15, old.PetHP/8) || h.MountHP >= old.MountHP+max(15, old.MountHP/8)
}

func (w *World) readyResidentCaptureReserve(e *entity, anchor aiWaypoint) bool {
	probe, bag := *e, *e.pets
	probe.pets = &bag
	active := w.petAt(e, e.pets.Battle)
	fit := 0
	if active != nil {
		fit = w.residentBattlePetValue(e, active)
	}
	route := residentNativeRouteByID(e.aiActor.resident.nativeRouteID)
	bestSlot, bestFit := -1, fit
	for slot, pet := range e.pets.Pets {
		if slot == e.pets.Battle || !w.residentBattlePetAvailable(e, slot) || pet.HP*4 < 3*w.petMaxHP(pet) ||
			residentRouteNeedsPet(route) && !w.residentRoutePetReady(e, route, slot) {
			continue
		}
		value := w.residentBattlePetValue(e, pet)
		if value <= bestFit {
			continue
		}
		bag.Battle = slot
		if w.residentCaptureTripReady(&probe, anchor) {
			bestSlot, bestFit = slot, value
		}
	}
	if bestSlot < 0 {
		return false
	}
	e.pets.Battle = bestSlot
	w.petsChanged(e)
	w.recordAIProfile(e.aiActor, "战宠", "试抓前换上已通过实战估算的"+e.pets.Pets[bestSlot].displayName())
	return true
}

func (w *World) residentCaptureTripReady(e *entity, anchor aiWaypoint) bool {
	bd := w.game.Battle
	target := bd.AreaAt(e.floor, anchor.x, anchor.y)
	if target == nil {
		return false
	}
	probe := *e
	player := w.playerFighter(&probe, 0)
	var pet *battle.Fighter
	if slot := e.pets.Battle; w.residentBattlePetAvailable(e, slot) {
		bag, copyPet := *e.pets, *e.pets.Pets[slot]
		bag.Pets[slot], probe.pets = &copyPet, &bag
		if w.petLoyalty(e, &copyPet) >= residentSafeBattleLoyalty {
			pet = w.petFighter(&probe, slot, 5)
		}
	}
	if !w.residentCaptureFightReady(e, target, player, pet) {
		return false
	}
	if current := bd.AreaAt(e.floor, e.x, e.y); current == target {
		return true
	}
	path := w.searchAIResidentPath(e, e.x, e.y, anchor, 85)
	if len(path) == 0 {
		return false
	}
	checked := map[int]bool{target.Index: true}
	x, y := e.x, e.y
	for _, dir := range path {
		x, y = x+MOVE[dir][0], y+MOVE[dir][1]
		area := bd.AreaAt(e.floor, x, y)
		if area == nil || area.ProbMax <= 0 || checked[area.Index] {
			continue
		}
		if !w.residentCaptureFightReady(e, area, player, pet) {
			return false
		}
		checked[area.Index] = true
	}
	return true
}

func (w *World) residentCaptureFightReady(e *entity, area *data.EncountArea, player, pet *battle.Fighter) bool {
	return w.residentSamplePressure(e, area, player, pet, residentCaptureFightPressure)
}

type residentPressure func(*battle.Battle, *battle.Fighter, *battle.Fighter, []*battle.Fighter) (bool, bool)

func (w *World) residentSamplePressure(e *entity, area *data.EncountArea, player, pet *battle.Fighter, pressure residentPressure) bool {
	if w.residentRecentTrainingDanger(e, e.aiActor.resident.training.known[area.Index]) {
		return false
	}
	// Sample the native group sizes, item gates, elements and enemy stats.
	// A separate RNG keeps planning from changing real encounters or captures.
	rng := rand.New(rand.NewPCG(uint64(area.Index), 23))
	combat := battle.New(rng)
	tested, risky := 0, 0
	for range 8 {
		specs := battle.PickEnemies(w.game.Battle, area, rng, w.encounterCharacter(e))
		if len(specs) == 0 {
			continue
		}
		tested++
		enemies := make([]*battle.Fighter, len(specs))
		for i, spec := range specs {
			enemies[i] = battle.NewEnemy(spec, battle.EnemySlot(i), w.game.Battle.Skills, rng)
		}
		worn, lethal := pressure(combat, player, pet, enemies)
		if lethal {
			return false
		}
		if worn {
			risky++
		}
	}
	return tested > 0 && risky*4 <= tested
}

func residentCaptureFightPressure(combat *battle.Battle, player, pet *battle.Fighter, enemies []*battle.Fighter) (worn, lethal bool) {
	// Focus the biggest threats first. Estimate cumulative retaliation while
	// clearing the pack, using the native midpoint damage for each pairing.
	slices.SortFunc(enemies, func(a, b *battle.Fighter) int {
		return cmp.Compare(combat.EstimateNormalHit(b, player), combat.EstimateNormalHit(a, player))
	})
	incomingPlayer, incomingPet := 0, 0
	for i, target := range enemies {
		damage := combat.EstimateNormalHit(player, target)
		if pet != nil {
			damage += combat.EstimateNormalHit(pet, target)
		}
		rounds := (target.HP + max(1, damage) - 1) / max(1, damage)
		for _, remaining := range enemies[i:] {
			incomingPlayer += rounds * combat.EstimateNormalHit(remaining, player)
			if pet != nil {
				incomingPet += rounds * combat.EstimateNormalHit(remaining, pet)
			}
		}
	}
	return residentIncomingPressure(player, pet, incomingPlayer, incomingPet)
}

func residentIncomingPressure(player, pet *battle.Fighter, incomingPlayer, incomingPet int) (bool, bool) {
	playerBudget := player.HP + residentMountAbsorption(player, player.HP)
	// Budget for several hits on the pet when enemies split their attacks.
	petPressure := incomingPet * 2 / 3
	return incomingPlayer*3 >= playerBudget*2 || pet != nil && petPressure*3 >= pet.HP*2,
		incomingPlayer >= playerBudget || pet != nil && petPressure >= pet.HP
}

func (w *World) tryResidentCaptureOpportunity(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	switch r.intent.Goal {
	case "train", "explore", "pet":
	default:
		return false
	}
	onRoute := r.nativeRouteID != ""
	if !onRoute && !now.Before(r.intent.Until) || now.Before(r.nextCaptureOpportunity) ||
		r.returning || r.trainingRoute != nil || r.abuPracticeTarget > 0 ||
		onRoute && (r.nativeRouteCaptureStop || r.nativeRouteFailures > 0) ||
		e.party != nil || !w.residentCaptureScriptReady(e) ||
		!r.livelihoodDue().IsZero() && w.residentCashShortfall(e) >= residentCashMaterialShortfall {
		return false
	}
	r.nextCaptureOpportunity = now.Add(12 * time.Second)
	anchor, name := w.residentBabyHuntOffer(e, 1)
	if name == "" {
		return false
	}
	var stopDuration time.Duration
	if onRoute {
		stopDuration = w.residentCaptureStopDuration(e, anchor)
		if stopDuration == 0 {
			return false
		}
	}
	state := w.residentDecisionState(e)
	ranking := w.rankResidentActions(e, state)
	best := ranking[0]
	if best.Script != residentCaptureScript.ID {
		return false
	}
	// A stop on a training route keeps the resident script: it carries the
	// stay deadline and hands back to the route afterwards.
	if _, ok := w.startResidentCapture(e, !onRoute); !ok {
		return false
	}
	if onRoute {
		r.nativeRouteCaptureStop = true
		r.script.expires = now.Add(stopDuration)
		w.recordAIProfile(e.aiActor, "路线暂留", "尝试捕获 Lv.1 "+name+"，随后接回原练级路线")
	} else {
		w.setResidentIntentRanking(e, best.Goal, best.Reason, ranking, &state)
	}
	w.aiActors.ruleDecisions++
	w.stepResidentScript(e)
	return true
}

func (w *World) residentCaptureStopDuration(e *entity, anchor aiWaypoint) time.Duration {
	local := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	hunt := w.game.Battle.AreaAt(e.floor, anchor.x, anchor.y)
	if local != nil && hunt != nil && local.Index == hunt.Index {
		return 75 * time.Second
	}
	const maxDetour = 24
	if max(abs(e.x-anchor.x), abs(e.y-anchor.y)) > maxDetour {
		return 0
	}
	path := w.searchAIResidentPath(e, e.x, e.y, anchor, maxDetour+8)
	if len(path) == 0 || len(path) > maxDetour {
		return 0
	}
	return 2 * time.Minute
}

func (w *World) stepResidentCaptureScript(e *entity, run *residentScriptRun) bool {
	area := w.game.Battle.AreaAt(e.floor, run.huntAnchor.x, run.huntAnchor.y)
	hp, _ := w.maxHPMP(e)
	if area == nil || !w.residentCaptureAreaReady(e, *area) || e.pets.freeCount() < 1 ||
		w.Rules.EncounterRate <= 0 || decisionHP(e.char.HP, hp) < 75 {
		w.finishResidentScript(e, "抓宠条件或当前战力已变化，重新选择目标", false)
		return true
	}
	e.aiActor.goal = "寻找 Lv.1 " + run.catchNames
	x, y := e.x, e.y
	local := w.game.Battle.AreaAt(e.floor, x, y)
	if local == nil || local.Index != area.Index || !w.walkResidentEncounterArea(e, aiWaypoint{x: x, y: y}, area.Index) {
		w.walkResidentPracticeArea(e, run.huntAnchor, area.Index)
	}
	if e.x != x || e.y != y || e.fight != nil {
		run.stagnant = 0
	} else if e.aiActor.nextStep.After(w.now()) && !e.aiActor.nextStep.Equal(e.aiActor.pacedStep) {
		w.retryResidentScript(e, "暂时走不到目标遇敌区", "")
	}
	return true
}
