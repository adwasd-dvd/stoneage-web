package world

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

const residentBrudeNPC = "file:300/sb_5b5.arg"

func (w *World) residentQuestTrialBlock(e *entity, plan activities.Plan) string {
	if plan.ID != "five-brothers" || e.eventDone(plan.Event) {
		return ""
	}
	for _, stage := range plan.Stage {
		if stage.Target.Action == "battle" {
			_, difficulty := w.residentBrudeTrial(e, w.residentActivityNPC(stage.Target))
			return difficulty
		}
	}
	return ""
}

// Forecast from the current loadout and available pets without advancing
// the battle RNG or changing the pet selected for other activities.
func (w *World) residentBrudeTarget(n *entity) (*battle.Fighter, *battle.Battle) {
	if n == nil || n.npc == nil || !slices.Contains(n.npc.Args, residentBrudeNPC) || w.game.Battle == nil {
		return nil, nil
	}
	ids := enemyNo(n.npc.Arg, 64)
	if len(ids) != 1 {
		return nil, nil
	}
	bd := w.game.Battle
	enemy := bd.Enemies[data.Atoi(ids[0])]
	if enemy == nil || bd.Temps[enemy.TempNo] == nil {
		return nil, nil
	}
	rnd := rand.New(rand.NewPCG(1015, 31))
	guardian := battle.NewEnemy(battle.EnemySpec{Enemy: enemy, Temp: bd.Temps[enemy.TempNo], Level: enemy.LvMax},
		battle.EnemySlot(0), bd.Skills, rnd)
	return guardian, battle.New(rnd)
}

func (w *World) residentBrudeTrial(e, n *entity) (int, string) {
	guardian, arena := w.residentBrudeTarget(n)
	if guardian == nil {
		return -1, ""
	}
	probe := *e
	player := w.playerFighter(&probe, 0)
	damage := arena.EstimateNormalHit(player, guardian)
	incoming := max(1, arena.EstimateNormalHit(guardian, player))
	survival := (player.HP + incoming - 1) / incoming
	turnsFor := func(petDamage int) int {
		perTurn := max(1, damage+petDamage)
		return (guardian.HP + perTurn - 1) / perTurn
	}
	current := e.pets.Battle
	turns := turnsFor(w.residentTrialPetDamage(e, current, guardian, arena))
	if turns <= max(1, survival) {
		return current, ""
	}
	best := -1
	for slot := range e.pets.Pets {
		if slot == current {
			continue
		}
		if n := turnsFor(w.residentTrialPetDamage(e, slot, guardian, arena)); n < turns {
			best, turns = slot, n
		}
	}
	if best >= 0 && turns <= max(1, survival) {
		return best, ""
	}
	return -1, fmt.Sprintf("%s Lv.%d · 预计需 %d 回合，当前耐久约能承受 %d 回合，先补给或提升战力",
		guardian.Name, guardian.Level, turns, survival)
}

func (w *World) residentTrialPetDamage(e *entity, slot int, guardian *battle.Fighter, arena *battle.Battle) int {
	if !w.residentBattlePetAvailable(e, slot) {
		return 0
	}
	pet := e.pets.Pets[slot]
	if pet.HP*4 < w.petMaxHP(pet)*3 || w.petLoyalty(e, pet) < 70 {
		return 0
	}
	probe, bag, status := *e, *e.pets, *pet
	bag.Pets[slot], probe.pets = &status, &bag
	fighter := w.petFighter(&probe, slot, 5)
	if arena.EstimateNormalHit(guardian, fighter) >= fighter.HP {
		return 0
	}
	return arena.EstimateNormalHit(fighter, guardian)
}

// Only count residents who can join immediately. The caller must be able
// to take a hit even if the guardian focuses on the original challenger.
func (w *World) residentBrudeHelpers(e, npc *entity, radius int) []*entity {
	if w.noHelpFloor(e.floor) || w.watchOnlyFloor(e.floor) || e.floor != npc.floor || e.party != nil {
		return nil
	}
	guardian, arena := w.residentBrudeTarget(npc)
	if guardian == nil {
		return nil
	}
	probe := *e
	player := w.playerFighter(&probe, 0)
	incoming := max(1, arena.EstimateNormalHit(guardian, player))
	safeTurns := (player.HP - 1) / incoming
	if safeTurns <= 0 {
		return nil
	}
	damage := arena.EstimateNormalHit(player, guardian) +
		w.residentTrialPetDamage(e, e.pets.Battle, guardian, arena)
	type contribution struct {
		peer *entity
		hit  int
	}
	var nearby []contribution
	for _, peer := range w.floors[e.floor] {
		distance := chebyshev(e, peer)
		if peer == e || distance > radius || !w.residentBrudeHelpEligible(peer, e.id) {
			continue
		}
		goal := aiWaypoint{x: e.x, y: e.y, radius: 1}
		if distance > 1 && (peer.fs&fsTell == 0 || len(w.searchAIResidentPath(peer, peer.x, peer.y, goal, radius+3)) == 0) {
			continue
		}
		state := *peer
		ally := w.playerFighter(&state, 1)
		if ally.HP*4 < ally.MaxHP*3 || ally.HP <= arena.EstimateNormalHit(guardian, ally) {
			continue
		}
		hit := arena.EstimateNormalHit(ally, guardian) +
			w.residentTrialPetDamage(peer, peer.pets.Battle, guardian, arena)
		nearby = append(nearby, contribution{peer: peer, hit: hit})
	}
	slices.SortFunc(nearby, func(a, b contribution) int {
		if order := cmp.Compare(b.hit, a.hit); order != 0 {
			return order
		}
		return cmp.Compare(a.peer.id, b.peer.id)
	})
	var helpers []*entity
	for _, helper := range nearby[:min(partyMax-1, len(nearby))] {
		helpers = append(helpers, helper.peer)
		damage += helper.hit
		if damage*safeTurns >= guardian.HP {
			return helpers
		}
	}
	return nil
}

func (w *World) residentBrudeHelpEligible(peer *entity, caller int) bool {
	if peer.aiActor == nil || peer.aiActor.owner != nil || peer.hidden() ||
		peer.busy() || peer.party != nil || residentHasFreight(peer) {
		return false
	}
	r := peer.aiActor.resident
	return r != nil && !r.returning && r.script == nil && r.nativeRouteID == "" && r.trainingRoute == nil &&
		(r.brudeHelpTarget == caller || !w.now().Before(r.brudeHelpUntil))
}

func (w *World) selectResidentBrudePet(e, npc *entity) bool {
	slot, _ := w.residentBrudeTrial(e, npc)
	if slot < 0 {
		return false
	}
	if slot != e.pets.Battle {
		e.pets.Battle = slot
		w.petsChanged(e)
		w.recordAIProfile(e.aiActor, "战宠", "为布鲁德试炼换上"+e.pets.Pets[slot].displayName())
	}
	return true
}

func (w *World) soloGoldHunt(e *entity, room *battleRoom) bool {
	if e.aiActor == nil || e.aiActor.owner != nil || e.aiActor.resident == nil || slices.Contains(w.Rules.NoEscapeFloors, e.floor) {
		return false
	}
	run := e.aiActor.resident.script
	return run != nil && run.entryID == goldCaptureScriptID && run.catch && run.catchLevel == 1 && run.catchNames == "斑尼迪克" &&
		!run.battleChosen && run.patrolFloor == e.floor && room != nil && room.practiceArea != nil && !room.pvp && room.npc == nil && room.onEnd == nil &&
		e.party == nil && len(room.members) <= 1 && w.game.Battle != nil &&
		room.practiceArea == w.game.Battle.AreaAt(e.floor, run.patrolPoint[0], run.patrolPoint[1])
}

func (w *World) goldHuntTargetPresent(e *entity, enemies []*battle.Fighter) bool {
	for _, foe := range enemies {
		if foe.Alive() && foe.Enemy() && foe.Seed != nil && foe.Seed.TempNo == 812 && foe.Level == 1 && foe.Seed.Capture && w.canCapture(e, foe) {
			return true
		}
	}
	return false
}

func (w *World) residentEscapesWildEncounter(e *entity, ft *fight) bool {
	room := ft.room
	if room.npc != nil || room.onEnd != nil || room.pvp || slices.Contains(w.Rules.NoEscapeFloors, e.floor) {
		return false
	}
	if e.aiActor.angelCombat == angelTransit {
		// An automatic escape by the leader dissolves the native party.
		// On the hunt approach, let the managed party judge ordinary danger.
		return e.floor != earthApproach || !e.eventNow(earthHunt) ||
			e.aiActor.resident.returning || !residentOwnTeam(e)
	}
	if e.aiActor.angelCombat == angelFangHunt {
		if w.residentPatrolsEarthFangArea(e) && residentOwnTeam(e) {
			// Let the expedition use ordinary danger checks. A forced escape
			// from a ghost-only encounter would disband the leader's party.
			return false
		}
		for _, enemy := range room.b.F {
			// 魔兽帖尼布 is the source named by the quest. Ghost-only
			// encounters consume supplies without advancing this objective.
			if earthFangEnemyInBattle(enemy) {
				return false
			}
		}
		return true
	}
	r := e.aiActor.resident
	if trip := r.gemRestock; trip != nil && trip.Step >= 0 && w.now().Before(trip.Until) && e.party == nil && len(room.members) == 1 && room.practiceArea != nil {
		return true
	}
	if r.doctorOut != nil && e.party == nil && len(room.members) == 1 && room.practiceArea != nil {
		return true
	}
	if r.doctorFirst != nil && e.party == nil && len(room.members) == 1 && room.practiceArea != nil {
		return w.doctorFirstEnemy(e) < 0
	}
	if r.doctorTraining != nil && e.party == nil && len(room.members) == 1 && room.practiceArea != nil {
		return !w.doctorAtCamp(e, room.practiceArea)
	}
	// A successful escape removes the actor from its party. Never impose
	// the solo script default on another player's or resident's group.
	if r.sharedAssist != nil || r.script != nil {
		if e.party != nil || len(room.members) > 1 || room.practiceArea == nil {
			return false
		}
		if shared := r.sharedAssist; shared != nil {
			task := e.assistTask
			if shared.entity != e || task == nil || task != shared.task || task.state != "running" {
				return false
			}
			if task.ranch != nil {
				return w.ranchEnemy(e) < 0
			}
			// Reserve the backpack for Abu supplies while searching for the doctor's baby.
			if c := task.capture; c != nil && c.doctor && ft.b != nil {
				if c.caught || !c.spot.matchesBattle(ft) {
					return true
				}
				for _, f := range ft.b.F {
					if f.Alive() && f.Enemy() && f.Level == 1 && f.Seed != nil && f.Seed.Capture && f.Seed.TempNo == c.spot.temp && w.canCapture(e, f) {
						return false
					}
				}
				return true
			}
			_, training := w.playerAssistWildPolicy(e, room.practiceArea)
			return task.travelEncounter(room.practiceArea, training)
		}
	}
	if w.skipStoneEncounter(e, ft) {
		return true
	}
	// The resident is here to catch the named Lv.1, not to train.
	if w.soloGoldHunt(e, room) && ft.b != nil {
		return !w.goldHuntTargetPresent(e, ft.b.F[:])
	}
	if (strings.HasPrefix(e.aiActor.goal, "前往转生守护兽出没处 · ") || e.aiActor.goal == guardianHuntGoal && w.guardianAvailableHere(e)) &&
		e.party == nil && len(room.members) == 1 && r.script == nil && r.sharedAssist == nil && w.residentSeeksRebirthGuardian(e) {
		return w.residentGuardianTarget(e, ft) < 0
	}
	if strings.HasPrefix(e.aiActor.goal, "前往精灵王房间 · ") && w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) && w.characterRebirthQualification(e) == "" {
		return true
	}
	if r.script != nil && r.script.arrival != nil && r.script.isPatrolEncounter(room.practiceArea) {
		// The route's escape setting ends at the destination.
		return false
	}
	if practice := r.training.fordePractice; practice != nil && room.practiceArea != nil {
		return practice.walkingBack || e.floor != practice.door.exitFloor || room.practiceArea.Index != practice.encounter
	}
	if ft.approachingTrainingArea(e) && ft.trainingApproach.Index != room.practiceArea.Index {
		return true
	}
	// Seeking a training spot can lead to a walk back to the village.
	// Only the active solo return leg is travel, never the field itself.
	if ft.residentGateReturn && r.training.gateLayover && e.floor == fishingOutskirts && !r.returning &&
		r.trainingRoute == nil && r.nativeRouteID == "" && r.script == nil && r.sharedAssist == nil && e.assistTask == nil &&
		e.party == nil && len(room.members) == 1 && room.practiceArea != nil && !residentHasFreight(e) {
		return true
	}
	if r.freightWalkHome || r.returning && (r.jiajiaCrystalRetreat != nil ||
		w.residentFiveBrothersRetreat(e) || r.destination.exitFloor == wuliVillageFloor) {
		return true
	}
	// A protected quest-paper transfer to Forde is travel, not a training stop.
	if e.floor == 31301 && r.destination.exitFloor == 5000 && e.party == nil &&
		(r.intent.Goal == "train" || r.intent.Goal == "explore") && e.eventNow(28) && w.hasItem(e, 2507) {
		return true
	}
	if run := r.script; run != nil {
		if !run.escapeEncounters || run.isPatrolEncounter(room.practiceArea) {
			return false
		}
		if run.script != nil && run.pc >= 0 && run.pc < len(run.script.Code) {
			switch scriptArg(run.script.Code[run.pc], 0) {
			case "encounter", "waitbattle":
				return false
			}
		}
		if run.entryID == residentCaptureScript.ID {
			target := w.game.Battle.AreaAt(run.entryFloor, run.huntAnchor.x, run.huntAnchor.y)
			return target == nil || e.floor != run.entryFloor || target.Index != room.practiceArea.Index
		}
		if run.catch && run.catchNames != "" && run.catchNames != "0" && ft.b != nil {
			names := strings.Split(run.catchNames, "|")
			for _, foe := range ft.b.F {
				if foe.Alive() && foe.Enemy() && foe.Seed != nil && foe.Seed.Capture &&
					(run.catchLevel <= 0 || foe.Level == run.catchLevel) && slices.Contains(names, foe.Name) && w.canCapture(e, foe) {
					return false
				}
			}
		}
		for _, plan := range residentActivities {
			if plan.ID == run.activityID {
				return !w.nativeActivityNeedsEncounter(e, plan, room.practiceArea)
			}
		}
		return true
	}
	if r.returning && e.party == nil && room.practiceArea != nil &&
		w.residentRecentTrainingDanger(e, r.training.known[room.practiceArea.Index]) {
		// On a retreat the next encounter can trigger before the resident
		// reaches an exit, even after it has abandoned the training route.
		return true
	}
	if r.intent.Goal == "quest" {
		bid := residentSelectedBid(r.intent)
		for _, plan := range residentActivities {
			if plan.ID == bid.Quest && plan.EscapeWild && !e.eventDone(plan.Event) {
				return !w.nativeActivityNeedsEncounter(e, plan, room.practiceArea)
			}
		}
	}
	route := residentNativeRouteByID(r.nativeRouteID)
	if r.returning || route == nil || route.WildBattles != activities.RouteEscapeWild {
		return false
	}
	// A successful native escape breaks up the party. Let a committed
	// resident team assess the encounter rather than automatically fleeing.
	if members, ok := residentSupportTrainingMembers(e); ok && r.supportRoute == route.ID &&
		len(room.members) == len(members) && slices.Contains(room.members, members[1]) && slices.Contains(room.members, members[2]) {
		return false
	}
	return e.floor != route.Destination.Floor || room.practiceArea == nil ||
		room.practiceArea.Index != route.Destination.Encounter
}

func (w *World) residentSupportPairNeedsWithdrawal(leader *entity, ft *fight) bool {
	peer := residentSupportTrainingPeer(leader)
	room := ft.room
	if peer == nil || peer.fight == nil || peer.fight.room != room || len(room.members) != 2 ||
		room.practiceArea == nil || room.pvp || room.npc != nil || room.onEnd != nil ||
		slices.Contains(w.Rules.NoEscapeFloors, leader.floor) {
		return false
	}
	for _, member := range room.members {
		defender := ft.b.F[member.fight.slot]
		if !defender.Alive() {
			continue
		}
		pressure := 0
		for _, foe := range ft.b.F {
			if foe.Alive() && foe.Side() != defender.Side() {
				pressure += ft.b.EstimateNormalHit(foe, defender)
			}
		}
		if pressure >= defender.HP+residentMountAbsorption(defender, defender.HP) {
			return true
		}
	}
	return false
}

// Reuse the game's damage model to favour opponents that can be removed
// quickly and are likely to hurt this character or its battle pet.
func (w *World) residentCombatTarget(e *entity, player *battle.Fighter, protect int) (slot, incoming, fastest int, canFinish, petReliable bool) {
	ft := e.fight
	pet := ft.b.F[ft.slot+5]
	if owned := w.petAt(e, ft.pet); owned != nil && pet.Alive() {
		petReliable = w.petLoyalty(e, owned) >= 70 && pet.HP*3 >= pet.MaxHP
	}
	slot, best, count := -1, 0, 0
	canFinish = false
	for _, foe := range ft.b.F {
		if !foe.Alive() || foe.Side() == player.Side() {
			continue
		}
		count++
		threat := ft.b.EstimateNormalHit(foe, player)
		incoming += threat
		if foe.Slot == protect {
			continue
		}
		power := ft.b.EstimateNormalHit(player, foe)
		if petReliable {
			power += ft.b.EstimateNormalHit(pet, foe)
		}
		if pet.Alive() {
			threat = max(threat, ft.b.EstimateNormalHit(foe, pet)/2)
		}
		turns := (foe.HP + max(1, power) - 1) / max(1, power)
		if fastest == 0 || turns < fastest {
			fastest = turns
		}
		value := 100*(threat+4)/(1+turns) + min(60, 100*power/max(1, foe.HP))
		if slot == -1 || value > best || value == best && foe.HP < ft.b.F[slot].HP {
			slot, best = foe.Slot, value
			canFinish = power >= foe.HP
		}
	}
	if petReliable || len(ft.room.members) > 1 {
		incoming /= 2
	}
	return slot, incoming, fastest, canFinish && count == 1 && slot >= 0 && protect < 0, petReliable
}

func (ft *fight) approachingTrainingArea(e *entity) bool {
	r := e.aiActor.resident
	area := ft.room.practiceArea
	return ft.trainingApproach != nil && ft.trainingApproach.Floor == e.floor && area != nil && area.Floor == e.floor &&
		e.party == nil && len(ft.room.members) == 1 && !r.returning && r.script == nil && r.sharedAssist == nil &&
		e.assistTask == nil && !residentHasFreight(e) && r.intent.Goal != "quest" && r.intent.Goal != "pet"
}

func (w *World) residentTrainingNeedsWithdrawal(e *entity, player *battle.Fighter, incoming, fastest, protected, target int, canFinish bool) bool {
	ft, r := e.fight, e.aiActor.resident
	room := ft.room
	area := room.practiceArea
	if protected >= 0 || area == nil ||
		e.party != nil || len(room.members) != 1 || r.script != nil || r.returning ||
		room.pvp || room.npc != nil || room.onEnd != nil || slices.Contains(w.Rules.NoEscapeFloors, e.floor) {
		return false
	}
	practice := r.training.fordePractice
	atFordePractice := practice != nil && !practice.walkingBack && e.floor == practice.door.exitFloor &&
		area.Floor == e.floor && area.Index == practice.encounter
	atMountCamp := r.mountCampArea != 0 && r.mountCampArea == area.Index && area.Floor == e.floor && r.intent.Goal == "pet"
	if !atFordePractice && !atMountCamp && (r.intent.Goal == "pet" || r.intent.Goal == "quest") {
		return false
	}
	route := residentNativeRouteByID(r.nativeRouteID)
	atTraining := ft.approachingTrainingArea(e) || atFordePractice || atMountCamp || e.aiActor.goal == "train" || r.training.assigned && r.training.area == area.Index ||
		route != nil && route.Destination.Floor == e.floor && route.Destination.Encounter == area.Index
	if !atTraining {
		return false
	}
	budget := player.HP + residentMountAbsorption(player, player.HP)
	if residentConcentratedPressure(ft, player, -1) >= budget {
		return !canFinish || !residentWinsBeforeCounter(ft, player, ft.b.F[target])
	}
	return fastest > 3 && incoming*2 >= budget
}

// Only rely on an immediate kill when the required attacks clearly go first.
func residentWinsBeforeCounter(ft *fight, player, foe *battle.Fighter) bool {
	if foe == nil || !player.NormalMelee() || player.NormalInitiative()*9 <= foe.NormalInitiative()*11 {
		return false
	}
	damage := ft.b.EstimateNormalHit(player, foe)
	if damage >= foe.HP {
		return true
	}
	pet := ft.b.F[ft.slot+5]
	return pet.Alive() && pet.NormalMelee() && pet.NormalInitiative()*9 > foe.NormalInitiative()*11 &&
		damage+ft.b.EstimateNormalHit(pet, foe) >= foe.HP
}

type residentTrainingLoadout struct {
	Attack, Defense, Health, Speed   int
	PetAttack, PetDefense, PetHealth int
	Sustain                          int
	Support                          int `json:"support,omitempty"`
}

func (w *World) residentTrainingLoadout(e *entity) residentTrainingLoadout {
	probe := *e
	player := w.playerFighter(&probe, 0)
	physical := player.EffectivePhysicalStats()
	loadout := residentTrainingLoadout{Attack: physical.Atk, Defense: physical.Def, Health: player.MaxHP, Speed: physical.Quick}
	if player.Ride != nil && player.Ride.HP > 0 {
		player.Ride.HP = player.Ride.MaxHP
		loadout.Health += residentMountAbsorption(player, player.MaxHP)
	}
	if w.residentHasHealingSpirit(e) {
		loadout.Sustain += 20
	}
	if slot := e.pets.Battle; w.residentBattlePetAvailable(e, slot) {
		pet := w.petAt(e, slot)
		if w.petLoyalty(e, pet) >= residentSafeBattleLoyalty {
			derived, _ := w.petDerive(pet)
			loadout.PetAttack, loadout.PetDefense, loadout.PetHealth = derived.Atk, derived.Def, derived.HP
			loadout.Sustain += w.residentPetHealPower(pet)
		}
	}
	return loadout
}

func (l residentTrainingLoadout) improvesOn(previous residentTrainingLoadout) bool {
	gain := func(now, before, minimum int) bool {
		return now-before >= max(minimum, before/8)
	}
	// A single higher stat must not hide a major regression elsewhere.
	if (l.Attack+l.PetAttack)*5 < (previous.Attack+previous.PetAttack)*4 ||
		l.Defense*5 < previous.Defense*4 ||
		(l.Health+l.PetHealth)*5 < (previous.Health+previous.PetHealth)*4 {
		return false
	}
	return gain(l.Attack, previous.Attack, 8) || gain(l.Defense, previous.Defense, 8) ||
		gain(l.Health, previous.Health, 20) || gain(l.Speed, previous.Speed, 12) ||
		gain(l.PetAttack, previous.PetAttack, 10) || gain(l.PetDefense, previous.PetDefense, 12) ||
		gain(l.PetHealth, previous.PetHealth, 40) || gain(l.Sustain, previous.Sustain, 10)
}

// strength is one weighted figure for comparing residents' loadouts:
// attack and defense of character and battle pet count in full, health in
// quarters (it is several times larger in scale), speed and sustain at half.
func (l residentTrainingLoadout) strength() int {
	return l.Attack + l.Defense + l.Health/4 + l.Speed/2 +
		l.PetAttack + l.PetDefense + l.PetHealth/4 + l.Sustain/2
}

// residentClearlyStrongerPercent is how much more overall strength another
// resident needs before a shared loss no longer applies to it (#523).
const residentClearlyStrongerPercent = 112

// clearlyStrongerThan compares overall strength rather than single stats:
// residents' builds differ, so one stat 1/8 higher (improvesOn) is not
// evidence that another resident would survive where this one lost.
func (l residentTrainingLoadout) clearlyStrongerThan(other residentTrainingLoadout) bool {
	return l.strength()*100 >= other.strength()*residentClearlyStrongerPercent
}

func (w *World) residentTrainingHasSupport(e *entity, previous residentTrainingLoadout) bool {
	if e.party == nil {
		return false
	}
	attack := 0
	for _, ally := range e.party.slots {
		if ally == nil || ally.id == e.id || ally.floor != e.floor {
			continue
		}
		attack += w.residentTrainingSupportAttack(ally, previous)
	}
	return attack >= previous.requiredSupport()
}

func (l residentTrainingLoadout) requiredSupport() int {
	minimum := max(60, (l.Attack+l.PetAttack)*3/2)
	if l.Support > 0 {
		minimum = max(minimum, l.Support+max(20, l.Support/5))
	}
	return minimum
}

func (w *World) residentTrainingSupportAttack(ally *entity, previous residentTrainingLoadout) int {
	loadout := w.residentTrainingLoadout(ally)
	hp, _ := w.maxHPMP(ally)
	if ally.char.HP >= 0 && ally.char.HP*4 < hp*3 ||
		loadout.Health < previous.Health*2/3 || loadout.Defense < previous.Defense*2/3 {
		return 0
	}
	return loadout.Attack + loadout.PetAttack
}

func (w *World) residentShouldRetreat(e *entity, player *battle.Fighter, incoming int, canFinish bool) bool {
	ft := e.fight
	if canFinish || ft.room.pvp || ft.room.npc != nil || ft.room.onEnd != nil ||
		slices.Contains(w.Rules.NoEscapeFloors, e.floor) {
		return false
	}
	r := e.aiActor.resident
	if residentIsNewcomer(e) && e.party == nil && ft.room.practiceArea != nil && incoming*2 >= player.HP &&
		(player.HP*4 <= player.MaxHP*3 || e.pets.Battle < 0) {
		return true
	}
	if incoming >= player.HP && (ft.room.practiceArea != nil &&
		(player.HP*5 < player.MaxHP*3 || e.pets.Battle < 0) ||
		r.livelihood != nil && !r.livelihood.Warned.IsZero() && player.HP*5 < player.MaxHP*3) {
		return true
	}
	return player.HP*10 < player.MaxHP*3 && (incoming >= player.HP || r.defeats > 0 || r.returning)
}

// A healthy-looking pet can still be one hit away from falling. Use the
// native damage estimate for the enemies actually in this battle.
func residentBattlePetAtRisk(ft *fight, pet *battle.Fighter) bool {
	if !pet.Alive() {
		return false
	}
	if pet.HP*5 < pet.MaxHP*2 {
		return true
	}
	return residentBattlePetMayFall(ft, pet) && pet.HP < pet.MaxHP
}

// Include two attacks concentrating on the same pet. Beyond the largest hit
// each extra opponent is a weaker signal because it can pick another target.
func residentBattlePetMayFall(ft *fight, pet *battle.Fighter) bool {
	if ft.room.pvp || !pet.Alive() {
		return false
	}
	return residentConcentratedPressure(ft, pet, -1) >= pet.HP
}

func residentConcentratedPressure(ft *fight, defender *battle.Fighter, excluded int) int {
	largest, next := 0, 0
	for _, foe := range ft.b.F {
		if !foe.Alive() || foe.Side() == defender.Side() || foe.Slot == excluded {
			continue
		}
		hit := ft.b.EstimateNormalHit(foe, defender)
		if hit > largest {
			largest, next = hit, largest
		} else {
			next = max(next, hit)
		}
	}
	return largest + next/2
}

func residentPetCanAttackToRemoveThreat(ft *fight, player, pet *battle.Fighter, target int) bool {
	if target < 0 || ft.cmd == nil || ft.cmd.Kind != battle.Attack || ft.cmd.Skill != nil || ft.cmd.Target != target {
		return false
	}
	foe := ft.b.F[target]
	if !foe.Alive() || 9*min(player.NormalInitiative(), pet.NormalInitiative()) <= 10*foe.NormalInitiative() {
		return false
	}
	power := ft.b.EstimateNormalHit(player, foe) + ft.b.EstimateNormalHit(pet, foe)
	// Allow for the normal damage roll, and only trade guarding for an
	// attack if removing this foe substantially reduces the remaining risk.
	return power*4 >= foe.HP*5 && residentConcentratedPressure(ft, pet, target)*3 < pet.HP*2
}

// D11 needs a fit pair to leave the victory tile. In a solo tour without
// field heals, avoid exposing the resident when the pet can finish alone.
// A missed estimate must not hold the resident in guard indefinitely.
func (w *World) guardSOTFinisher(e *entity, ft *fight, target int) bool {
	if !sotGuardian(ft.room.npc) || len(ft.room.members) != 1 || e.party != nil ||
		e.assistTask == nil || !e.assistTask.sotAttempted || e.assistTask.start.ID != sotPrefix+"D-11" ||
		ft.b.Turn > 2*len(sotBattle.foes) {
		return false
	}
	b, n := sotProgress(e)
	pet, foe := ft.b.F[ft.slot+5], ft.b.F[target]
	hero := ft.b.F[ft.slot]
	// With several guards still attacking, shield a vulnerable character
	// who cannot finish the target alone. A reliable pet keeps attacking.
	protect := ft.b.Turn < 3 && hero.HP < residentConcentratedPressure(ft, hero, target)*5 &&
		ft.b.EstimateNormalHit(hero, foe) < foe.HP
	return b == 1 && n == 11 && (ft.b.EstimateNormalHit(pet, foe) >= foe.HP || protect) &&
		!w.residentHasHealingSpirit(e) && w.residentRecoverySlotFor(e, true, false, ft.b.F[ft.slot].MaxHP) < 0
}

// Share a committed normal-attack target with the allied fighter closest
// in initiative. This also lets residents follow a human teammate's target.
