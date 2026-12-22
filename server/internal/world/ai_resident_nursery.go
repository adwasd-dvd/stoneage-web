package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func residentHumanDragon(temp int) bool {
	// Use the canonical reward templates, not the enemy IDs or pet names.
	for _, choice := range fiveBrothersRewards {
		if temp == choice.petTemplate {
			return true
		}
	}
	return false
}

func (w *World) residentWantsBaby(e *entity, temp, sprite int) bool {
	dragon := residentHumanDragon(temp)
	if !dragon && (w.game.Ride == nil || w.mountSprite(e, sprite) == 0) {
		return false
	}
	if !dragon && e.pets.Ride >= 0 {
		return false
	}
	owned := 0
	for _, pet := range e.pets.Pets {
		if pet == nil {
			continue
		}
		if dragon && residentHumanDragon(pet.TempNo) && pet.GetLevel == 1 ||
			!dragon && w.mountSprite(e, w.petSprite(pet)) != 0 && pet.GetLevel == 1 {
			if !measuredResidentGrowth(pet) {
				return false
			}
			owned++
		}
	}
	return owned == 0 || owned == 1 && e.pets.freeCount() >= 3
}

func (w *World) residentWantsOrdinaryBaby(e *entity, temp int) bool {
	return w.residentOrdinaryProspect(e, temp, false)
}

// Directed hunts can still select a second candidate for a specific job.
// A casual trial reserves a slot, or two with active inventory management.
func (w *World) residentOrdinaryProspect(e *entity, temp int, directed bool) bool {
	if residentHumanDragon(temp) || e.char.Level < 12 {
		return false
	}
	if !directed {
		room := w.residentIntakeRoom(e)
		spare := 1
		if w.residentLedgerMode() == residentLedgerOn {
			spare = residentPetBufferSlots
		}
		if room.pets <= spare || !w.residentOptionalPetRoom(e, room) {
			return false
		}
	}
	owned := 0
	for _, pet := range e.pets.Pets {
		if pet == nil {
			continue
		}
		if pet.Born != nil && pet.GetLevel == 1 && pet.Level < 6 && !pet.EventPet {
			return false
		}
		if pet.TempNo == temp {
			owned++
		}
	}
	return owned == 0 || directed && owned == 1 && e.char.Level >= 25 && e.pets.freeCount() >= 3
}

func (w *World) residentBabyHuntOffer(e *entity, freeSlots int) (aiWaypoint, string) {
	at, t := w.residentBabyHuntTarget(e, freeSlots)
	if t == nil {
		return at, ""
	}
	return at, t.Name
}

func (w *World) residentBabyHuntTarget(e *entity, freeSlots int) (aiWaypoint, *data.EnemyTemp) {
	r, now := e.aiActor.resident, w.now()
	if r.returning || r.script != nil || e.party != nil || e.pets.freeCount() < freeSlots ||
		e.char.Charm < 30 || now.Before(r.nextBabyHunt) || w.Rules.EncounterRate <= 0 || w.game.Battle == nil {
		return aiWaypoint{}, nil
	}
	hp, _ := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*4 < hp*3 {
		return aiWaypoint{}, nil
	}
	if goal, mount := w.residentWildMountTarget(e); mount != nil {
		return goal, mount
	}
	for _, spot := range babyHuntSpots {
		if e.floor != spot.floor || e.char.Level < spot.minLevel || max(abs(e.x-spot.x), abs(e.y-spot.y)) > 64 {
			continue
		}
		template := w.game.Battle.Temps[spot.temp]
		area := w.game.Battle.AreaAt(e.floor, spot.x, spot.y)
		if template == nil || area == nil ||
			spot.area != 0 && spot.area != area.Index ||
			!(w.residentWantsBaby(e, spot.temp, template.Image) || w.residentOrdinaryProspect(e, spot.temp, freeSlots == 1)) ||
			!w.residentCaptureAreaReady(e, *area) || !w.residentAreaOffersBaby(e, *area, spot.temp) {
			continue
		}
		goal := aiWaypoint{x: spot.x, y: spot.y, radius: 2}
		if goal.reached(e.x, e.y) || len(w.searchAIResidentPath(e, e.x, e.y, goal, 80)) != 0 {
			return goal, template
		}
	}
	return aiWaypoint{}, nil
}

// Find local level-one mounts in the actual encounter table. Use the same
// appearance mapping, capture requirements and mob group gates as the game.
type residentMountHunt struct {
	floor, temp int
	at          aiWaypoint
	nextCheck   time.Time
}

func (w *World) residentWildMountOffer(e *entity) (aiWaypoint, string) {
	at, t := w.residentWildMountTarget(e)
	if t == nil {
		return at, ""
	}
	return at, t.Name
}

func (w *World) residentWildMountTarget(e *entity) (aiWaypoint, *data.EnemyTemp) {
	if w.game.Ride == nil || e.pets.Ride >= 0 || e.char.Level < 18 {
		return aiWaypoint{}, nil
	}
	bd := w.game.Battle
	cache, now := &e.aiActor.resident.mountHunt, w.now()
	if cache.floor == e.floor && now.Before(cache.nextCheck) {
		area := bd.AreaAt(e.floor, cache.at.x, cache.at.y)
		if template := bd.Temps[cache.temp]; template != nil && area != nil &&
			w.residentWantsBaby(e, template.TempNo, template.Image) && w.residentCaptureAreaReady(e, *area) {
			return cache.at, template
		}
		if cache.temp == 0 {
			return aiWaypoint{}, nil
		}
	}
	*cache = residentMountHunt{floor: e.floor, nextCheck: now.Add(12 * time.Second)}
	closest, target := aiWaypoint{}, (*data.EnemyTemp)(nil)
	distance := 65
	for _, area := range w.aiActors.training[e.floor] {
		x, y := clamp(e.x, area.X1, area.X2), clamp(e.y, area.Y1, area.Y2)
		if max(abs(x-e.x), abs(y-e.y)) >= distance {
			continue
		}
		if !w.residentCaptureAreaReady(e, area) {
			continue
		}
		template := w.residentMountInArea(e, bd, area, "")
		if template == nil {
			continue
		}
		for dx := -3; dx <= 3; dx++ {
			for dy := -3; dy <= 3; dy++ {
				at := aiWaypoint{x: x + dx, y: y + dy}
				d := max(abs(e.x-at.x), abs(e.y-at.y))
				covered := bd.AreaAt(e.floor, at.x, at.y)
				if d >= distance || covered == nil || covered.Index != area.Index ||
					d != 0 && !w.aiWalkable(e.floor, at.x, at.y) {
					continue
				}
				closest, target, distance = at, template, d
			}
		}
	}
	if target != nil && (distance == 0 || len(w.searchAIResidentPath(e, e.x, e.y, closest, 85)) > 0) {
		cache.at, cache.temp = closest, target.TempNo
		return closest, target
	}
	return aiWaypoint{}, nil
}

// Verify player-facing guide coordinates against the actual overlapping
// encounter area, including enemies' capture flags and group requirements.
func (w *World) residentAreaOffersBaby(e *entity, area data.EncountArea, temp int) bool {
	return w.residentAreaOffersCapture(e, area, temp, true)
}

func (w *World) residentAreaOffersCapture(e *entity, area data.EncountArea, temp int, babyOnly bool) bool {
	return w.residentAreaOffersLevel(e, area, temp, babyOnly, 0)
}
func (w *World) residentAreaOffersLevel(e *entity, area data.EncountArea, temp int, babyOnly bool, minLevel int) bool {
	if area.ProbMax <= 0 {
		return false
	}
	bd := w.game.Battle
	for i, id := range area.Groups {
		group := bd.Groups[id]
		if group == nil || area.GroupProbs[i] <= 0 ||
			group.AppearItem > 0 && !w.hasItem(e, group.AppearItem) || group.HideItem > 0 && w.hasItem(e, group.HideItem) {
			continue
		}
		for j, id := range group.Enemies {
			enemy := bd.Enemies[id]
			if enemy == nil || group.Probs[j] <= 0 || enemy.TempNo != temp || babyOnly && enemy.LvMin != 1 || minLevel > 0 && enemy.LvMax < minLevel || enemy.PetFlag == 0 {
				continue
			}
			ready := true
			for _, item := range captureNeeds[temp] {
				ready = ready && w.hasItem(e, item)
			}
			if ready {
				return true
			}
		}
	}
	return false
}

func (w *World) residentCaptureAreaReady(e *entity, area data.EncountArea) bool {
	r := e.aiActor.resident
	if w.residentRecentTrainingDanger(e, r.training.known[area.Index]) {
		return false
	}
	pet := w.petAt(e, e.pets.Battle)
	gap := 5
	if pet != nil && pet.Level*4 >= e.char.Level*3 &&
		pet.HP*4 >= 3*w.petMaxHP(pet) && w.petLoyalty(e, pet) >= 55 {
		gap = 12
	}
	bd := w.game.Battle
	total, high := 0, 0
	for i, id := range area.Groups {
		group := bd.Groups[id]
		if group == nil || area.GroupProbs[i] <= 0 ||
			group.AppearItem > 0 && !w.hasItem(e, group.AppearItem) || group.HideItem > 0 && w.hasItem(e, group.HideItem) {
			continue
		}
		for j, id := range group.Enemies {
			enemy := bd.Enemies[id]
			if enemy == nil || group.Probs[j] <= 0 {
				continue
			}
			weight := area.GroupProbs[i] * group.Probs[j]
			total += weight
			if (enemy.LvMin+enemy.LvMax)/2 > e.char.Level+gap {
				high += weight
			}
		}
	}
	return total > 0 && high*3 < total
}

func (w *World) residentMountInArea(e *entity, bd *data.BattleData, area data.EncountArea, name string) *data.EnemyTemp {
	for i, id := range area.Groups {
		group := bd.Groups[id]
		if group == nil || area.GroupProbs[i] == 0 ||
			group.AppearItem > 0 && !w.hasItem(e, group.AppearItem) || group.HideItem > 0 && w.hasItem(e, group.HideItem) {
			continue
		}
		for j, enemyID := range group.Enemies {
			enemy := bd.Enemies[enemyID]
			if enemy == nil || group.Probs[j] == 0 || enemy.LvMin != 1 || enemy.PetFlag == 0 {
				continue
			}
			template := bd.Temps[enemy.TempNo]
			if template == nil || !w.game.Ride.Rideable(template.Image) ||
				name != "" && (template.Name != name || w.mountSprite(e, template.Image) == 0) ||
				!w.residentWantsBaby(e, template.TempNo, template.Image) {
				continue
			}
			hasRequiredItems := true
			for _, id := range captureNeeds[enemy.TempNo] {
				hasRequiredItems = hasRequiredItems && w.hasItem(e, id)
			}
			if hasRequiredItems {
				return template
			}
		}
	}
	return nil
}

func (w *World) stepResidentBabyHunt(e *entity) bool {
	goal, name := w.residentBabyHuntOffer(e, 2)
	if name == "" {
		return false
	}
	r, now := e.aiActor.resident, w.now()
	label := "找 Lv.1 " + name + "宝宝"
	if e.aiActor.goal != label || r.babyHuntStarted.IsZero() {
		if !w.residentCaptureTripReady(e, goal) {
			r.nextBabyHunt = now.Add(45 * time.Second)
			return false
		}
		r.babyHuntStarted = now
		w.recordAIProfile(e.aiActor, "抓宠计划", label)
		w.pauseResidentTraining(e)
	}
	if now.Sub(r.babyHuntStarted) >= 90*time.Second {
		r.nextBabyHunt = now.Add(7 * time.Minute)
		r.babyHuntStarted = time.Time{}
		return false
	}
	e.aiActor.goal = label
	if goal.reached(e.x, e.y) || w.game.Battle.AreaAt(e.floor, e.x, e.y) == w.game.Battle.AreaAt(e.floor, goal.x, goal.y) {
		w.residentTrain(e, goal)
	} else {
		w.walkAIResident(e, goal)
		if !e.aiActor.nextStep.Equal(e.aiActor.pacedStep) {
			r.nextBabyHunt = now.Add(5 * time.Minute)
		}
	}
	return true
}

func (w *World) residentBabyTarget(e *entity, player *battle.Fighter) int {
	r, ft := e.aiActor.resident, e.fight
	if !w.aiActors.adaptiveTraining || r.returning || ft.room.pvp ||
		ft.room.npc != nil || ft.room.onEnd != nil || len(ft.room.members) != 1 ||
		player.HP*2 < player.MaxHP || e.pets.freeCount() < residentDirectedCaptureMinimumSlots(r) {
		return -1
	}
	if r.doctorFirst != nil {
		if ft.babyCaptureAttempts >= 4 {
			return -1
		}
		return w.doctorFirstEnemy(e)
	}
	if r.marlon != nil {
		return w.marlonTarget(e, player)
	}
	if ft.babyCaptureAttempts >= 4 && (r.script == nil || r.script.entryID != residentCaptureScript.ID) {
		return -1
	}
	if run := r.script; run != nil {
		if !run.catch || run.catchLevel != 1 || run.catchNames == "" {
			return -1
		}
		if run.entryID == residentCaptureScript.ID &&
			(run.huntCaught || ft.room.practiceArea == nil ||
				ft.room.practiceArea != w.game.Battle.AreaAt(run.entryFloor, run.huntAnchor.x, run.huntAnchor.y)) {
			return -1
		}
		for _, foe := range ft.b.F {
			if foe.Alive() && foe.Enemy() && foe.Level == 1 && foe.Seed != nil && foe.Seed.Capture &&
				slices.Contains(strings.Split(run.catchNames, "|"), foe.Name) &&
				w.canCapture(e, foe) {
				return foe.Slot
			}
		}
		return -1
	}
	if r.practicePet != nil {
		return -1
	}
	for _, target := range ft.b.F {
		if target.Alive() && target.Enemy() && target.Level == 1 && target.Seed != nil && target.Seed.Capture &&
			w.canCapture(e, target) && (w.residentWantsBaby(e, target.Seed.TempNo, target.Sprite) ||
			w.residentWantsOrdinaryBaby(e, target.Seed.TempNo)) && battle.CaptureRate(player, target) > 0 {
			return target.Slot
		}
	}
	return -1
}

// Only a directed hunt can use the battle pet to weaken its protected baby.
func (w *World) residentCaptureMercy(e *entity, target int) *battle.Command {
	ft := e.fight
	run := e.aiActor.resident.script
	pet := ft.b.F[ft.slot+5]
	if ((run == nil || !run.catch) && e.aiActor.resident.marlon == nil && e.aiActor.resident.doctorFirst == nil && (e.assistTask == nil || e.assistTask.ranch == nil)) || ft.pet < 0 || ft.petCmd != nil || !pet.Alive() ||
		pet.Loyalty < 80 || pet.Status() != battle.StNone || ft.b.F[target].HP <= 1 {
		return nil
	}
	for slot, skill := range pet.Skills {
		if skill != nil && skill.Func == "PETSKILL_ShowMercy" && skill.Field != 2 &&
			pet.ForgottenSkillMask()&(1<<slot) == 0 {
			return &battle.Command{Kind: battle.Attack, Target: target, Skill: skill}
		}
	}
	return nil
}

func (w *World) residentBabyTrialCommand(e *entity, player *battle.Fighter) *battle.Command {
	if e.trainingPets() {
		return nil
	}
	ft, r := e.fight, e.aiActor.resident
	if !w.aiActors.adaptiveTraining || r.returning || r.script != nil || ft.b.Turn != 0 ||
		ft.room.pvp || ft.room.npc != nil || ft.room.onEnd != nil || len(ft.room.members) != 1 ||
		!w.Rules.ShareExp || player.Level < 15 || player.HP*4 < player.MaxHP*3 {
		return nil
	}
	for _, enemy := range ft.b.F {
		if enemy.Alive() && enemy.Enemy() && enemy.Level > 5 {
			return nil
		}
	}
	// Only a supervised practice bid extends MM past ordinary trial age.
	if r.practicePet != nil && r.practicePet == w.petAt(e, ft.pet) && w.residentMarefiaTrainee(e, r.practicePet) {
		return nil
	}
	slot := w.residentTrainee(e, false)
	if slot < 0 || slot == ft.pet {
		return nil
	}
	// A first-turn baby trial would replace the very pet that qualifies
	// this outdoor approach to Abu. Keep it only while the offer is valid.
	if e.floor == fishingOutskirts && r.trainingRoute == &residentDungeons[1] &&
		r.intent.Goal == "pet" && r.practicePet != nil &&
		ft.pet == e.pets.Battle && w.petAt(e, ft.pet) == r.practicePet {
		if active := ft.b.F[ft.slot+5]; active.Alive() && active.HP*4 >= active.MaxHP*3 &&
			w.residentAbuPetPractice(e).target > 0 {
			return nil
		}
	}
	ft.swapTo = slot
	return &battle.Command{Kind: battle.PetSwap, Target: -1, Swap: w.petFighter(e, slot, ft.slot+5)}
}

func (w *World) residentBabyForPractice(e *entity) int {
	return w.residentTrainee(e, true)
}

func (w *World) residentTrainee(e *entity, supervised bool) int {
	starter, investment := -1, -1
	bestForecast := 0
	for slot, pet := range e.pets.Pets {
		active := pet != nil && pet == e.aiActor.resident.practicePet && (fordTraining(e, pet) || e.floor == fishingOutskirts || e.floor == 10103 && kelPracticeStage(e, pet) || e.floor == 5540 && poruPracticeStage(e, pet))
		// Start with a healthy baby. Keep an ongoing supervised session
		// through ordinary chip damage, with recovery between fights.
		minHP := 75
		if active {
			minHP = 50
		}
		first := w.residentMarefiaTrainee(e, pet)
		issuedYearBeast := pet != nil && pet.Trans == 0 && pet.TempNo >= 901 && pet.TempNo <= 904
		if pet == nil || pet.incubating() || pet.Level >= 16 && !issuedYearBeast && !doctorRecruit(e, pet) && !supervised || slot == e.pets.Ride || pet.Away || pet.EventPet || pet.Guard ||
			e.pets.Standby&(1<<slot) != 0 || !w.residentRaisedFromLevelOne(pet) ||
			pet.HP*100 < w.petMaxHP(pet)*minHP && !(supervised && w.marefiaVillageRation(e, pet) >= 0) || w.petLoyalty(e, pet) < 50 {
			continue
		}
		target := w.residentPetPracticeTarget(e, pet)
		if first && !supervised {
			target = 6
		}
		if pet.Level >= target || slot == e.pets.Battle && !active && target == 6 {
			continue
		}
		if active || doctorRecruit(e, pet) || supervised && first {
			return slot
		}
		if target == 6 {
			if starter < 0 {
				starter = slot
			}
			continue
		}
		projection := w.residentPetForecast(pet).At140
		if projection != nil {
			if value := projection.trainingValue(); investment < 0 || value > bestForecast {
				investment, bestForecast = slot, value
			}
		}
	}
	if investment >= 0 {
		return investment
	}
	return starter
}

// Before a long scenery walk, small meat drops can occupy most of the
// space needed for the next camp's medicines and tickets. On an active
// practice trip use an ordinary field ration only when the nominal amount
// fits the resident or the active trainee after ordinary emergency care.
// Above the level-40 cap, Blue and Ford legs have their own dose budgets.
func (w *World) useMarefiaPracticeMeat(e *entity, m *Pet) bool {
	if m == nil || m.LimitLevel > 40 || e.aiActor.entity != e || e.aiActor.resident.practicePet != m || w.petAt(e, e.pets.Battle) != m || m.HP <= 0 ||
		e.aiActor.owner != nil || e.party != nil || e.assistTask != nil || e.window != nil || e.busy() ||
		residentHasFreight(e) {
		return false
	}
	petGap := w.petMaxHP(m) - m.HP
	hp, _ := w.maxHPMP(e)
	gap := 0
	if e.char.HP > 0 && !e.toxicated {
		gap = hp - e.char.HP
	}
	// Conserve large doses when the next camp load is short. Leave
	// small drops alone when medicine and space are both plentiful.
	if max(gap, petGap) <= 0 || w.freeBagSlots(e) >= campDoses+2 && w.gemDoses(e) >= campDoses {
		return false
	}
	// Prefer a single unstackable serving over opening another stack.
	// Medicines and reserved supplies are never substitutes here.
	best, amount := -1, 0
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		it := e.inv[slot]
		d := w.itemDef(it)
		if !residentMeat(d) || d.CanPile || it.QuestReward || it.Merged ||
			residentReservesQuestItem(e, it.ID) || w.reserveHaroHerb(e, it.ID) {
			continue
		}
		if n := argNum(d.Argument, "体", 0); n < 100 && n <= max(gap, petGap) && n > amount {
			best, amount = slot, n
		}
	}
	if best < 0 {
		return false
	}
	if petGap >= amount {
		w.useRecoveryField(e, e, best, w.itemDef(e.inv[best]), m)
	} else {
		w.useRecoveryField(e, e, best, w.itemDef(e.inv[best]), nil)
	}
	return e.inv[best] == nil
}

func (w *World) marefiaVillageRation(e *entity, pet *Pet) int {
	if e.floor != 1000 || pet == nil || pet.HP <= 0 || pet.LimitLevel < 15 || !w.residentMarefiaTrainee(e, pet) || pet.HP*4 >= w.petMaxHP(pet)*3 {
		return -1
	}
	return w.residentRecoverySlotFor(e, true, false, w.petMaxHP(pet)-pet.HP)
}

func marefiaPracticeGoal(m *Pet) string {
	if m.LimitLevel == 60 || m.LimitLevel == 65 || m.LimitLevel == 70 || m.LimitLevel == 75 || m.LimitLevel == 79 {
		return practiceTripFor(m.LimitLevel).training()
	}
	if m.LimitLevel == 50 {
		return "带玛蕾菲雅练到 50 级，准备去森林洞窟"
	}
	if m.LimitLevel == 55 {
		return "带玛蕾菲雅练到 55 级，准备去奇努伊"
	}
	if m.LimitLevel == 45 {
		return "带玛蕾菲雅练到 45 级，准备去碧青洞窟"
	}
	if m.LimitLevel == 35 || m.LimitLevel == 40 {
		return fmt.Sprintf("带玛蕾菲雅练到 %d 级，准备从加加村过桥", m.LimitLevel)
	}
	if m.LimitLevel == 30 {
		return "带玛蕾菲雅练到 30 级，准备去卡鲁它那看风景"
	}
	if m.LimitLevel == 25 {
		return "带玛蕾菲雅练到 25 级，准备去米兰达机场看风景"
	}
	if m.LimitLevel == 20 {
		return "带玛蕾菲雅练到 20 级，准备去柯尔克看风景"
	}
	if m.LimitLevel == 15 {
		return "带玛蕾菲雅练到 15 级，准备过愿藏桥去卡坦"
	}
	return firstMarefiaPracticeGoal
}

const firstMarefiaPracticeGoal = "带玛蕾菲雅练到 10 级，准备去萨姆吉尔村看风景"

// A box can award the same enemy. Check the owner's quest and necklace,
// not the pet template alone. Provenance isn't persisted.
func (w *World) residentMarefiaTrainee(e *entity, pet *Pet) bool {
	// Stop at the previous five-level checkpoint. A single battle can
	// otherwise carry the spirit past the last usable necklace level.
	if pet != nil && pet.Level >= 70 && w.needsCampaignStones(e, pet) {
		return false
	}
	if pet == nil || pet.TempNo != transPetRebel || pet.EnemyID != 1479 || pet.Level >= pet.LimitLevel || pet.Owner != e.char.ID {
		return false
	}
	switch pet.LimitLevel {
	case 10:
		if pet.Level < 1 {
			return false
		}
	case 30:
		if !poruPracticeStage(e, pet) {
			return false
		}
	case 45, 50, 55, 60, 65, 70, 75, 79:
		if !fordTraining(e, pet) {
			return false
		}
	case 25, 35, 40:
		if !kelPracticeStage(e, pet) {
			return false
		}
	case 15, 20:
		if pet.Level < pet.LimitLevel-5 || (e.floor != 1000 && e.floor != fishingOutskirts && !(w.aiActors != nil && w.aiActors.petFirstCampaign && residentCampaignProfile(e) && e.floor == fishingVillage)) {
			return false
		}
	default:
		return false
	}
	return e.eventDone(70) && w.hasItem(e, 19624) && !w.fixedResidentLeveling(e)
}

// A first-rebirth transport recall near the village gate would otherwise
// walk a trainee straight back into town on every attempt to reach camp.
func (w *World) firstMarefiaBeforeTransport(e *entity) bool {
	if e.floor != fishingVillage && e.floor != fishingOutskirts {
		return false
	}
	if e.floor == fishingVillage && e.eventNow(70) && w.shinzoLeg(e) == shinzoGrandma {
		return true
	}
	if !e.eventDone(70) {
		return false
	}
	slot := w.residentPetPracticeOffer(e)
	return slot >= 0 && w.residentMarefiaTrainee(e, e.pets.Pets[slot]) && !w.residentWorkBlocked(e, residentBid{Goal: "pet"})
}

func (w *World) residentPetPracticeTarget(e *entity, pet *Pet) int {
	if w.residentMarefiaTrainee(e, pet) {
		return pet.LimitLevel
	}
	if pet != nil && pet.Level == 15 && pet == w.petAt(e, e.pets.Battle) && w.katanTrainee(e, e.pets.Battle) {
		return 16
	}
	if doctorRecruit(e, pet) {
		return min(30, petMaxLevel(pet))
	}
	// The four issued horse year-beasts are explicit campaign investments.
	// First reach Lv16, then continue to a practical Lv25 milestone even if a
	// veteran currently wins. Once a supervised session is underway, keep the
	// year-beast in practice up to the resident's level. This lets its real
	// growth catch up without sending an unready pet to the veteran's route.
	if pet != nil && pet.Trans == 0 && pet.TempNo >= 901 && pet.TempNo <= 904 &&
		e.char.Level >= 15 && petMaxLevel(pet) >= 16 {
		if w.fixedResidentLeveling(e) && pet.Level >= 20 && w.petAt(e, e.pets.Battle) == pet {
			// The selected slot survives a reload; the in-memory practice pointer does not.
			return min(e.char.Level, petMaxLevel(pet))
		}
		if pet.Level < 16 {
			return 16
		}
		if active := w.petAt(e, e.pets.Battle); active == pet && e.aiActor.resident.practicePet == pet {
			return min(e.char.Level, petMaxLevel(pet))
		}
		return min(min(25, e.char.Level), petMaxLevel(pet))
	}
	if e.char.Level < 43 || pet.Level < 6 || petMaxLevel(pet) < 16 || !measuredResidentGrowth(pet) {
		return 6
	}
	// Reassess ordinary prospects at 16 before committing another
	// supervised leg. Do not replace a veteran outside the practice area.
	if pet.Level >= 16 {
		if pet.LimitLevel > 0 || pet.CommissionID != 0 || pet.EventPet || pet.Egg != nil || !w.residentRaisedFromLevelOne(pet) || pet.Level >= 25 && katanProspect(pet) {
			return 16
		}
		veteran := w.petAt(e, e.pets.Battle)
		if pet == e.aiActor.resident.practicePet {
			veteran = e.aiActor.resident.previousBattlePet
		}
		if veteran == nil || veteran == pet {
			return 16
		}
		if pet.Level < 25 && w.residentPetInvestmentUpgrade(pet, []*Pet{veteran}) {
			return 25
		}
		if limit := w.residentMountPracticeLimit(e, pet, veteran); limit > 0 {
			return limit
		}
		// Finish the outskirts session at 25. Only restart at home with
		// the veteran available, then keep the same comparison on the road.
		r := e.aiActor.resident
		if pet.Level >= 25 && r.circuit != nil && r.circuit.villageFloor == fishingVillage &&
			(e.floor == fishingVillage || r.practicePet == pet && (r.mountCampArea != 0 || r.abuPracticePet == pet)) &&
			(w.game.Ride == nil || w.mountSprite(e, w.petSprite(pet)) == 0) &&
			w.residentPetInvestmentUpgrade(pet, []*Pet{veteran}) {
			return min(veteran.Level, e.char.Level, petMaxLevel(pet), nextPracticeReview(pet.Level))
		}
		return 16
	}
	if w.game.Ride != nil && e.pets.Ride < 0 && w.mountSprite(e, w.petSprite(pet)) != 0 {
		return 16
	}
	growth := w.petExt(pet)
	if len(growth.Real) != 4 || len(growth.Grow) != 4 {
		return 6
	}
	reference := visiblePetGrowthValue(growth.Grow)
	active := w.petAt(e, e.pets.Battle)
	if pet == e.aiActor.resident.practicePet {
		active = e.aiActor.resident.previousBattlePet
	}
	if active != nil && active != pet {
		candidate, current := w.residentPetForecast(pet).At140, w.residentPetForecast(active).At140
		if candidate != nil && current != nil && candidate.Level == current.Level {
			if candidate.trainingValue()*100 >= current.trainingValue()*residentPetInvestmentPercent {
				return 16
			}
			return 6
		}
		return 6
	}
	if visiblePetGrowthValue(growth.Real)*100 >= reference*105 {
		return 16
	}
	return 6
}

// Forecast on a copy using growth since capture. Compare both builds with
// the same veteran, even while the candidate temporarily takes its slot.
func (w *World) residentMountPracticeLimit(e *entity, pet, veteran *Pet) int {
	if w.game.Ride == nil || e.pets.Ride >= 0 || !measuredResidentGrowth(pet) || w.rideRequirements(e, pet, false) != "ok" {
		return 0
	}
	limit := min(petMaxLevel(pet), learnRide(e), e.char.Level+RideLevel)
	if limit <= pet.Level {
		return 0
	}
	probe, bag := *e, *e.pets
	probe.pets = &bag
	bag.Battle = -1
	for i, p := range bag.Pets {
		if p == veteran {
			bag.Battle = i
			break
		}
	}
	if bag.Battle < 0 {
		return 0
	}
	base := w.residentMountValue(&probe, nil)
	if w.residentMountValue(&probe, pet) > base {
		// Stop extending a mature candidate once it can help in real combat.
		if pet.Level >= 25 {
			return 0
		}
		return min(25, limit)
	}
	grown := *pet
	grown.Level = limit
	elapsed := pet.Level - petGrowthStartLevel(pet)
	for i, stat := range []*int{&grown.Vital, &grown.Str, &grown.Tgh, &grown.Dex} {
		gain := *stat - pet.Born[i]
		if gain < 0 {
			return 0
		}
		*stat += gain * (limit - pet.Level) / elapsed
	}
	grown.HP = w.petMaxHP(&grown)
	if w.residentMountValue(&probe, &grown) <= base {
		return 0
	}
	if pet.Level < 25 {
		return min(25, limit)
	}
	// Keep milestones fixed between reviews, including after a level jump.
	return min(limit, nextPracticeReview(pet.Level))
}

func nextPracticeReview(level int) int {
	return 25 + ((level-25)/residentPracticeLevels+1)*residentPracticeLevels
}

// A single battle can cross several levels. Reuse the nursery decision
// even if the pet now exceeds the riding course or the practice goal.
func (w *World) residentSubstituteLimit(e *entity, pet *Pet) int {
	r := e.aiActor.resident
	if pet == nil || r.practicePet != pet || r.previousBattlePet == nil || pet.Level < 16 || pet.LimitLevel != 0 || pet.EventPet ||
		doctorRecruit(e, pet) || pet.TempNo >= 901 && pet.TempNo <= 904 || katanProspect(pet) || !w.residentRaisedFromLevelOne(pet) {
		return 0
	}
	// Lineup selection precedes clearing the completed Abu commitment.
	// Finish the first floor before considering another leg from the village.
	if e.floor == 10001 && r.abuPracticeInvestment && r.abuPracticeRoute == "" &&
		r.abuPracticePet == pet && r.abuPracticeTarget == 25 && pet.Level >= r.abuPracticeTarget {
		return r.abuPracticeTarget
	}
	return w.residentPetPracticeTarget(e, pet)
}

func (w *World) residentRaisedFromLevelOne(pet *Pet) bool {
	if pet.Born == nil || pet.Trans != 0 {
		return false
	}
	if pet.GetLevel == 1 {
		return true
	}
	// Catching sets GetLevel, while native NPC awards leave it at zero.
	if pet.GetLevel != 0 || w.game.Battle == nil {
		return false
	}
	source := w.game.Battle.Enemies[pet.EnemyID]
	return source != nil && source.LvMin == 1 && source.LvMax == 1
}

const residentPetTrailLevel = 8

var residentPetTrailAnchor = aiWaypoint{x: 365, y: 440}

var residentPetMarinusTrail = []aiWaypoint{
	{x: 156, y: 628}, {x: 188, y: 596}, {x: 220, y: 564}, {x: 252, y: 532},
	{x: 284, y: 510}, {x: 318, y: 530}, {x: 352, y: 497}, {x: 386, y: 470}, residentPetTrailAnchor,
}

var residentPetSamugirTrail = []aiWaypoint{
	{x: 581, y: 540}, {x: 633, y: 492}, {x: 599, y: 461}, {x: 565, y: 427}, {x: 531, y: 393},
	{x: 497, y: 364}, {x: 463, y: 398}, {x: 429, y: 430}, {x: 395, y: 461}, residentPetTrailAnchor,
}

// A Samugir resident can receive the spirit in Marinas. Use the
// nearby nursery until the two trails meet, without changing home.
func (w *World) practiceCircuit(e *entity, pet *Pet) *aiResidentCircuit {
	home := e.aiActor.resident.circuit
	if pet != nil && pet.LimitLevel >= 15 && pet.LimitLevel <= 20 && w.aiActors != nil && w.aiActors.petFirstCampaign && residentCampaignProfile(e) && (e.floor == fishingVillage || e.floor == fishingOutskirts && e.x < residentPetTrailAnchor.x) && w.residentMarefiaTrainee(e, pet) {
		return &fishingCircuit
	}
	if pet != nil && pet.LimitLevel >= 15 && w.residentMarefiaTrainee(e, pet) {
		return &samugirCircuit
	}
	if home.villageFloor == samugirCircuit.villageFloor && (e.floor == fishingVillage || e.floor == fishingOutskirts && e.x < residentPetTrailAnchor.x) && w.residentMarefiaTrainee(e, pet) {
		return &fishingCircuit
	}
	return home
}

func (c *aiResidentCircuit) petPracticeTrail() []aiWaypoint {
	if c.villageFloor == samugirCircuit.villageFloor {
		return residentPetSamugirTrail
	}
	return residentPetMarinusTrail
}

func (w *World) residentPetPracticeAnchor(e *entity, petLevel int) (aiWaypoint, *data.EncountArea) {
	return w.practiceAnchorForCircuit(e, petLevel, e.aiActor.resident.circuit)
}

func (w *World) practiceAnchorForCircuit(e *entity, petLevel int, circuit *aiResidentCircuit) (aiWaypoint, *data.EncountArea) {
	anchor := circuit.training[e.aiActor.resident.doorOffset]
	maxEnemyLevel := 5
	if petLevel >= 6 {
		maxEnemyLevel = petLevel + 2
		anchor = aiWaypoint{x: 156, y: 628}
		if circuit.villageFloor == samugirCircuit.villageFloor {
			anchor = aiWaypoint{x: 581, y: 540}
		}
	}
	if petLevel >= residentPetTrailLevel {
		anchor = residentPetTrailAnchor
	}
	bd := w.game.Battle
	area := bd.AreaAt(fishingOutskirts, anchor.x, anchor.y)
	if area == nil || area.ProbMax <= 0 || !w.game.Tiles.Walkable(w.game.Floors[fishingOutskirts], anchor.x, anchor.y) ||
		w.residentRecentTrainingDanger(e, e.aiActor.resident.training.known[area.Index]) {
		return aiWaypoint{}, nil
	}
	if !w.practiceEnemiesWithin(e, area, maxEnemyLevel) {
		return aiWaypoint{}, nil
	}
	if petLevel >= 6 {
		probe := *e
		probe.char.Level = petLevel
		if !w.residentTrainingAreaFitsWithin(&probe, area, 16, 20) {
			return aiWaypoint{}, nil
		}
	}
	return anchor, area
}

func (w *World) residentCampaignYearBeast(e *entity) int {
	for slot, pet := range e.pets.Pets {
		if pet != nil && pet.Trans == 0 && pet.TempNo >= 901 && pet.TempNo <= 904 &&
			pet.Level < w.residentPetPracticeTarget(e, pet) {
			return slot
		}
	}
	return -1
}

func (w *World) residentPetPracticeOffer(e *entity) int {
	r := e.aiActor.resident
	// Do not consume the MM departure rations on another baby at the
	// village gate. A supervised trip already in progress can finish.
	if e.floor == fishingVillage && r.practicePet == nil && w.deferTrainingForMM(e) {
		if _, m, _ := journeyPet(e); m != nil && m.Level < 79 {
			return -1
		}
	}
	// Do not start a new nursery trip while the dedicated pair is
	// eligible for a cave departure. This does not authorize any fare.
	if e.floor == fishingVillage && r.practicePet == nil && w.aiActors != nil && w.aiActors.petFirstCampaign &&
		residentCampaignProfile(e) && !e.aiActor.mmCareOnly && e.aiActor.mmTarget != nil &&
		w.residentOnPetCaveTrip(e) {
		return -1
	}
	circuit := r.circuit
	if r.practicePet != nil && e.floor != fishingVillage {
		if _, ok := w.residentMountCamp(e, e.pets.Battle); ok {
			return e.pets.Battle
		}
	}
	field := mmPracticeFloor(e) || e.floor == 1200 || e.floor == 10103 || e.floor == 5542 || e.floor == 5540
	if (!field && e.floor != fishingOutskirts && e.floor != fishingVillage && e.floor != 1000 && e.floor != circuit.villageFloor && e.floor != circuit.homeFloor) ||
		e.char.Level < 15 || r.returning || r.script != nil || e.party != nil ||
		r.nativeRouteID != "" || r.trainingRoute != nil || residentHasFreight(e) ||
		!w.Rules.ShareExp || w.Rules.EncounterRate <= 0 || w.game.Battle == nil {
		return -1
	}
	slot := w.residentBabyForPractice(e)
	// Keep ordinary trainees first. Only extend the supervised village
	// route for a fish already in battle, never a wild encounter swap.
	if slot < 0 {
		active := e.pets.Battle
		pet := w.petAt(e, active)
		if pet != nil && pet.Level == 15 && (r.practicePet == nil || r.practicePet == pet) && w.katanTrainee(e, active) {
			minHP := 75
			if r.practicePet == pet && e.floor == fishingOutskirts {
				minHP = 50
			}
			if pet.HP*100 >= w.petMaxHP(pet)*minHP && w.petLoyalty(e, pet) >= 50 {
				slot = active
			}
		}
	}
	if slot < 0 {
		return -1
	}
	hp, _ := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*4 < hp*3 {
		return -1
	}
	if field {
		pet := e.pets.Pets[slot]
		if !(fordTraining(e, pet) || kelPracticeStage(e, pet) || poruPracticeStage(e, pet)) || !w.residentMarefiaTrainee(e, pet) || !w.fieldPracticeReady(e, slot) {
			return -1
		}
		return slot
	}
	circuit = w.practiceCircuit(e, e.pets.Pets[slot])
	if (e.floor == 1000 || e.floor == fishingVillage) && e.floor != circuit.villageFloor {
		return -1
	}
	level := e.pets.Pets[slot].Level
	anchor, area := w.practiceAnchorForCircuit(e, level, circuit)
	radius := 18
	if level >= 6 {
		radius = 120
	}
	if area == nil {
		if _, ok := w.residentMountCamp(e, slot); ok || w.residentMountAbuReady(e, slot) {
			return slot
		}
		return -1
	}
	if e.floor == fishingOutskirts && max(abs(e.x-anchor.x), abs(e.y-anchor.y)) > radius {
		if level < residentPetTrailLevel || !slices.ContainsFunc(circuit.petPracticeTrail(), func(step aiWaypoint) bool {
			return max(abs(e.x-step.x), abs(e.y-step.y)) <= 65
		}) {
			return -1
		}
	}
	return slot
}

// When village XP has run out, test the candidate in the ordinary Abu
// planner before changing the active pet. Never make this swap in the wild.
func (w *World) residentMountAbuReady(e *entity, slot int) bool {
	r := e.aiActor.resident
	pet := w.petAt(e, slot)
	if pet == nil || pet.Level < 24 || r.circuit == nil || e.floor != r.circuit.villageFloor || e.aiActor.owner != nil ||
		e.busy() || e.bus != nil || e.assistTask != nil || r.sharedAssist != nil || r.practicePet != nil ||
		r.abuPracticePet != nil || e.pets.Battle == slot || !w.residentBattlePetAvailable(e, e.pets.Battle) ||
		!w.residentBattlePetAvailable(e, slot) || pet.TempNo >= 901 && pet.TempNo <= 904 || doctorRecruit(e, pet) || katanProspect(pet) ||
		pet.LimitLevel > 0 || !w.residentRaisedFromLevelOne(pet) {
		return false
	}
	target := w.residentPetPracticeTarget(e, pet)
	if target <= pet.Level {
		return false
	}
	// At 24 the village trail can already be below the XP threshold.
	// Only bridge that final level on a supervised, unpaid first-floor plan.
	if pet.Level == 24 {
		if target != 25 || e.floor != fishingVillage || w.residentCashShortfall(e) > 0 ||
			w.game.Ride != nil && w.mountSprite(e, w.petSprite(pet)) != 0 || w.residentTrainee(e, true) != slot {
			return false
		}
		if _, area := w.practiceAnchorForCircuit(e, pet.Level, w.practiceCircuit(e, pet)); area != nil {
			return false
		}
	}
	// Restoration requires a healthy veteran, so require it at departure too.
	veteran := w.petAt(e, e.pets.Battle)
	if veteran.HP*2 < w.petMaxHP(veteran) {
		return false
	}
	probe, profile, resident, bag := *e, *e.aiActor, *r, *e.pets
	probe.aiActor, profile.resident, probe.pets = &profile, &resident, &bag
	resident.practicePet, resident.previousBattlePet = pet, veteran
	bag.Battle = slot
	plan := w.residentAbuPetPractice(&probe)
	if pet.Level == 24 {
		return plan.floor == 10001 && plan.target == 25 && plan.nextRoute == nil && !plan.recovery && !plan.forSeaLoyalty
	}
	return plan.target > pet.Level
}

func (w *World) stepResidentPetPractice(e *entity) bool {
	return w.stepResidentPetPracticeFor(e, nil)
}

// A failed capture or a stale generic bid may fall back to ordinary
// practice, but never authorize training a newly eligible spirit.
func (w *World) stepResidentPetPracticeFor(e *entity, trainee *Pet) bool {
	slot := w.residentPetPracticeOffer(e)
	if slot < 0 {
		return false
	}
	r := e.aiActor.resident
	pet := e.pets.Pets[slot]
	target := w.residentPetPracticeTarget(e, pet)
	label := "村外带练" + pet.displayName()
	if w.residentMarefiaTrainee(e, pet) {
		if trainee != pet {
			return false
		}
		if slot := w.marefiaVillageRation(e, pet); slot >= 0 {
			before := pet.HP
			w.useRecoveryField(e, e, slot, w.itemDef(e.inv[slot]), pet)
			return pet.HP > before
		}
		if w.recoverResidentFieldPet(e) || w.useMarefiaPracticeMeat(e, pet) {
			return true
		}
		label = marefiaPracticeGoal(pet)
		if mmFourthFloor(e) && pet.LimitLevel == 79 {
			label = mmFourthAdvice
		}
	} else if trainee != nil {
		return false
	} else if stop, ok := w.residentMountCamp(e, slot); ok {
		if r.intent.Goal != "pet" || !w.now().Before(r.intent.Until) {
			return false
		}
		if e.floor == fishingVillage {
			if w.startMountCampSupply(e, pet) {
				return true
			}
			npc := w.fishingTrainingTransport()
			if npc == nil || !w.stepResidentTrainingTransport(e, npc, stop) {
				return false
			}
			if e.floor == stop.floor {
				w.pauseResidentTraining(e)
				w.beginResidentPractice(e, slot)
				r.mountCampArea = stop.encounter
				w.beginCampTrial(e, pet, stop)
			}
			return true
		}
		if pet.HP*4 < w.petMaxHP(pet)*3 {
			return w.recoverResidentFieldPet(e)
		}
		e.aiActor.goal = fmt.Sprintf("在%s带练%s，Lv.%d 复查培养收益", stop.name, pet.displayName(), target)
		markResidentActivity(e, activityPetPractice)
		w.walkResidentPracticeArea(e, aiWaypoint{x: stop.x, y: stop.y}, stop.encounter)
		return true
	} else if w.residentMountAbuReady(e, slot) {
		// A fallback bid cannot keep the trainee selected on the next tick.
		if r.intent.Goal != "pet" || !w.now().Before(r.intent.Until) {
			return false
		}
		w.pauseResidentTraining(e)
		w.beginResidentPractice(e, slot)
		if w.game.Ride == nil || w.mountSprite(e, w.petSprite(pet)) == 0 {
			if plan := w.residentAbuPetPractice(e); plan.target > pet.Level {
				w.commitResidentAbuPractice(e, plan)
				r.abuPracticeInvestment = !plan.recovery && plan.nextRoute == nil
			}
		}
		e.aiActor.goal = fmt.Sprintf("去阿布培养%s，Lv.%d 复查培养收益", pet.displayName(), target)
		markResidentActivity(e, activityPetPractice)
		return true
	} else if target > 6 {
		label = fmt.Sprintf("培养%s到 Lv.%d，准备去阿布继续练", pet.displayName(), target)
	}
	if e.aiActor.goal != label {
		w.pauseResidentTraining(e)
	}
	e.aiActor.goal = label
	markResidentActivity(e, activityPetPractice)
	circuit, side := w.practiceCircuit(e, pet), r.doorOffset
	if trainee != nil && pet.LimitLevel == 30 {
		if e.floor == 5542 {
			w.walkAIResident(e, poruPracticeExit)
			return true
		}
		if a := w.game.Battle.AreaAt(e.floor, e.x, e.y); a == nil || a.Index != poruPracticeArea {
			w.walkAIResident(e, poruPracticeAnchor)
			return true
		}
		w.beginResidentPractice(e, slot)
		w.walkResidentPracticeArea(e, poruPracticeAnchor, poruPracticeArea)
		return true
	}
	if trainee != nil && fordTraining(e, pet) {
		w.beginResidentPractice(e, slot)
		site := practiceTripFor(pet.LimitLevel).site()
		w.walkResidentPracticeArea(e, site.anchor, site.area)
		return true
	}
	if trainee != nil && kelPracticeStage(e, pet) {
		if e.floor == 1200 {
			w.walkAIResident(e, kelPracticeExit)
			return true
		}
		w.beginResidentPractice(e, slot)
		w.walkResidentPracticeArea(e, kelPracticeAnchor, 81)
		return true
	}
	switch e.floor {
	case circuit.homeFloor:
		w.walkAIResident(e, circuit.leaveHome[side])
	case circuit.villageFloor:
		w.walkAIResident(e, circuit.leaveVillage[side])
	default:
		anchor, area := w.practiceAnchorForCircuit(e, pet.Level, circuit)
		if here := w.game.Battle.AreaAt(e.floor, e.x, e.y); here == nil || here.Index != area.Index {
			if pet.Level >= residentPetTrailLevel {
				trail := circuit.petPracticeTrail()
				index := slices.Index(trail, r.destination)
				if index < 0 || max(abs(e.x-trail[index].x), abs(e.y-trail[index].y)) > 90 {
					index = nearestResidentWaypoint(trail, e.x, e.y)
				}
				if index+1 < len(trail) && trail[index].reached(e.x, e.y) {
					index++
				}
				anchor = trail[index]
			} else {
				anchor.radius = 0
			}
			w.walkAIResident(e, anchor)
			return true
		}
		w.beginResidentPractice(e, slot)
		if pet.TempNo >= 901 && pet.TempNo <= 904 && w.useResidentYearBeastExperienceBean(e) {
			return true
		}
		w.walkResidentPracticeArea(e, anchor, area.Index)
	}
	return true
}

func (w *World) beginResidentPractice(e *entity, slot int) {
	r, pet := e.aiActor.resident, e.pets.Pets[slot]
	if r.practicePet != pet || e.pets.Battle != slot {
		if e.pets.Battle != slot {
			r.previousBattlePet = w.petAt(e, e.pets.Battle)
		} else if fordTraining(e, pet) && pet.LimitLevel >= 50 {
			r.previousBattlePet = w.fordVeteran(e, pet)
		}
		r.practicePet, e.pets.Battle = pet, slot
		w.petsChanged(e)
	}
}

const noviceExperienceBean = 26143 // 新手豆

func (w *World) useResidentYearBeastExperienceBean(e *entity) bool {
	if e.busy() || e.window != nil || e.isFollower() {
		return false
	}
	def := w.game.Items[noviceExperienceBean]
	if def == nil || def.UseFunc != "ITEM_Addexp" || def.Field == 1 {
		return false
	}
	power := argNum(def.Argument, "增", 0)
	minutes := argNum(def.Argument, "分", 0)
	if power <= 0 || minutes <= 0 || minutes >= 172800 ||
		e.addExp.secs > 0 && e.addExp.power >= power {
		return false
	}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		if item := e.inv[slot]; item != nil && item.ID == def.ID && !item.QuestReward {
			w.useAddExp(e, slot, def, nil)
			w.recordAIProfile(e.aiActor, "道具使用", "年兽带练时使用"+def.Name)
			return true
		}
	}
	return false
}

func (w *World) recordResidentBabyGrowth(e *entity, p *Pet, before int) {
	if e.aiActor == nil || e.aiActor.resident == nil || p.EventPet || !w.residentRaisedFromLevelOne(p) || before >= 6 || p.Level < 6 {
		return
	}
	growth := w.petExt(p).Real
	if len(growth) == 4 {
		text := fmt.Sprintf("%s从 Lv.1养到 Lv.%d，实际每级攻 %.2f、防 %.2f、敏 %.2f、耐久 %.2f",
			p.displayName(), p.Level, float64(growth[0])/100, float64(growth[1])/100,
			float64(growth[2])/100, float64(growth[3])/100)
		if w.awardResidentMilestone(e, fmt.Sprintf("raised-pet:%d", p.TempNo), 4) {
			text += " · 首次培养 +4 分"
		}
		w.recordAIProfile(e.aiActor, "宠物成长", text)
	}
}

const residentAbuPetPracticeGoal = "在阿布洞窟补练主战宠"

func (w *World) stepResidentCommittedAbuPractice(e *entity) bool {
	r := e.aiActor.resident
	if r.abuPracticeTarget == 0 {
		return false
	}
	pet := w.petAt(e, e.pets.Battle)
	active := pet != nil && pet == r.abuPracticePet && w.now().Before(r.abuPracticeRouteUntil) &&
		w.residentCashShortfall(e) < residentCashMaterialShortfall
	if active && pet.Level >= r.abuPracticeTarget && e.floor == 10006 && r.abuPracticeRoute == "" {
		if plan := w.residentAbuPetPractice(e); plan.recovery {
			w.commitResidentAbuPractice(e, plan)
			return w.travelAIResident(e)
		}
	}
	if !active || pet.Level >= r.abuPracticeTarget {
		r.abuPracticeRoute, r.abuPracticeRouteUntil, r.abuPracticeTarget = "", time.Time{}, 0
		r.abuPracticePet = nil
		r.clearLedgerPetPractice()
		if r.intent.Goal == "pet" {
			r.intent, r.nextIntent = residentIntent{}, time.Time{}
		}
		return false
	}
	if r.returning || r.defeats > 0 || w.residentAbuPetPractice(e).target == 0 {
		return false
	}
	return w.travelAIResident(e)
}

type residentAbuPractice struct {
	floor, area, target int
	anchor              aiWaypoint
	forSeaLoyalty       bool
	recovery            bool
	nextRoute           *activities.NativeRoute
}

func (w *World) commitResidentAbuPractice(e *entity, plan residentAbuPractice) {
	r := e.aiActor.resident
	pet := w.petAt(e, e.pets.Battle)
	renewed := r.abuPracticeTarget == plan.target && r.abuPracticePet == pet &&
		(plan.nextRoute == nil || r.abuPracticeRoute == plan.nextRoute.ID)
	r.clearLedgerPetPractice()
	r.abuPracticeTarget, r.abuPracticePet = plan.target, pet
	r.abuPracticeRouteUntil = w.now().Add(35 * time.Minute)
	switch {
	case renewed:
	case plan.forSeaLoyalty:
		w.recordAIProfile(e.aiActor, "脱困补救", fmt.Sprintf("去练忠诚：在阿布六楼把%s练到 Lv.%d，忠诚达到海路要求", r.abuPracticePet.displayName(), plan.target))
	case plan.nextRoute != nil && !plan.recovery:
		w.recordAIProfile(e.aiActor, "脱困补救", fmt.Sprintf("去练宠：把%s练到 Lv.%d，达到%s的战宠条件", r.abuPracticePet.displayName(), plan.target, plan.nextRoute.Title))
	}
	if plan.nextRoute != nil {
		r.abuPracticeRoute = plan.nextRoute.ID
	} else {
		r.abuPracticeRoute = ""
		w.recordAIProfile(e.aiActor, "养宠准备", fmt.Sprintf("在阿布六楼补练%s到 Lv.%d，再按实际战力比较下一路线", r.abuPracticePet.displayName(), plan.target))
	}
}

func (w *World) residentAbuPetPractice(e *entity) residentAbuPractice {
	return w.residentAbuPetPracticePlan(e, false)
}

func (w *World) residentAbuPetPracticePlan(e *entity, recoverHere bool) residentAbuPractice {
	plan, _ := w.inspectResidentAbuPetPractice(e, recoverHere)
	return plan
}

func (w *World) inspectResidentAbuPetPractice(e *entity, recoverHere bool) (residentAbuPractice, string) {
	r := e.aiActor.resident
	switch {
	case e.char.Level < 43:
		return residentAbuPractice{}, "人物未达阿布补练门槛（43 级）"
	case e.party != nil || r.returning || r.script != nil || r.nativeRouteID != "" || residentHasFreight(e) || r.defeats > 0:
		return residentAbuPractice{}, "正在组队、返程、执行其他行程或战败恢复，先完成当前行动"
	case !w.Rules.ShareExp || w.Rules.EncounterRate <= 0 || w.game.Battle == nil:
		return residentAbuPractice{}, "当前线路未启用补练所需的遇敌和共享经验"
	case w.now().Before(r.retryTrainingRoute):
		return residentAbuPractice{}, "此前路线失败，尚未到复查时间"
	}
	fish := w.katanTrainee(e, e.pets.Battle)
	investing := fish || w.residentTrainingSupportNeed(e) != nil ||
		r.practicePet != nil && r.practicePet == w.petAt(e, e.pets.Battle)
	// Ordinary pet investment can coexist with an available character route.
	// Committing it must not turn it into an emergency fallback on the next tick.
	recovering := recoverHere || r.training.gateLayover || r.abuPracticeTarget > 0 && r.abuPracticeRoute == "" && !r.abuPracticeInvestment
	if e.char.Level > 60 && !investing && !recovering {
		return residentAbuPractice{}, "人物已超过常规补练等级，当前也没有补练需求"
	}
	c, abu := r.circuit, &residentDungeons[1]
	if (e.floor != fishingOutskirts && e.floor != c.villageFloor && e.floor != c.homeFloor && residentDungeonAt(e.floor) != abu) ||
		len(abu.waypoints(c)) == 0 || r.trainingRoute != nil && r.trainingRoute != abu {
		return residentAbuPractice{}, "当前地图或行程没有已验证的阿布入口"
	}
	if !w.residentBattlePetAvailable(e, e.pets.Battle) {
		return residentAbuPractice{}, "目前没有可出战的主宠"
	}
	pet := w.petAt(e, e.pets.Battle)
	plan := residentAbuPractice{floor: 10006, area: 78, target: (3*e.char.Level + 3) / 4, anchor: residentAbuSixthHunt}
	if pet.Level < 25 {
		plan = residentAbuPractice{floor: abu.floor, area: 72, target: 25, anchor: abu.hunt}
	}
	if fish {
		plan.target = 25
	} else if r.abuPracticePet == pet && r.abuPracticeTarget > pet.Level && w.now().Before(r.abuPracticeRouteUntil) {
		plan.target, plan.nextRoute = r.abuPracticeTarget, residentNativeRouteByID(r.abuPracticeRoute)
	} else if target := w.residentSeaLoyaltyPracticeTarget(e, pet); target > 0 {
		plan.target, plan.forSeaLoyalty = target, true
	} else if e.char.Level >= 48 {
		if target, route := w.residentPetPracticeRoute(e, pet); route != nil {
			plan.target, plan.nextRoute = target, route
		}
	}
	if plan.nextRoute != nil && plan.floor == 10006 && (r.training.gateLayover || r.abuPracticePet == pet && r.abuPracticeTarget > pet.Level && w.now().Before(r.abuPracticeRouteUntil)) {
		plan.recovery = true
	}
	if recovering && plan.floor == 10006 && plan.nextRoute == nil && !plan.forSeaLoyalty {
		plan.recovery = true
		plan.target = pet.Level + 1
	}
	// The nursery temporarily assigns its trainee to the battle slot.
	// Do not let the Abu offer reinterpret it as an unrestricted veteran.
	if limit := w.residentSubstituteLimit(e, pet); limit > 0 {
		if pet.Level >= limit {
			return residentAbuPractice{}, "候补已达到本次带练上限"
		}
		if plan.target > limit {
			if plan.nextRoute != nil || plan.forSeaLoyalty {
				return residentAbuPractice{}, "补练会超过候补带练上限"
			}
			plan.target = limit
		}
	}
	loyalty := residentSeaMinPetLoyalty
	if plan.recovery || plan.forSeaLoyalty {
		loyalty = residentSafeBattleLoyalty
	}
	hp, _ := w.maxHPMP(e)
	switch {
	case pet.Level < 16:
		return residentAbuPractice{}, "主战宠未达阿布补练门槛（16 级）"
	case pet.Level >= plan.target || petMaxLevel(pet) < plan.target:
		return residentAbuPractice{}, "主战宠已达到补练目标或无法再升到目标等级"
	case residentDungeonAt(e.floor) == abu && e.floor > plan.floor:
		return residentAbuPractice{}, "当前已在目标练级层下方"
	case pet.HP*4 < 3*w.petMaxHP(pet):
		return residentAbuPractice{}, "主战宠体力不足四分之三，先治疗"
	case w.petLoyalty(e, pet) < loyalty:
		return residentAbuPractice{}, "主战宠忠诚不足，无法稳定出战补练"
	case e.char.HP >= 0 && e.char.HP*4 < 3*hp:
		return residentAbuPractice{}, "人物体力不足四分之三，先治疗"
	case w.residentRecentTrainingDanger(e, r.training.known[plan.area]) ||
		w.residentRecentTrainingDanger(e, r.training.known[-abu.floor]):
		return residentAbuPractice{}, "阿布有当前配置尚未克服的危险战报"
	}
	probe := *e
	if e.floor == c.villageFloor || e.floor == c.homeFloor || plan.recovery && e.floor == 10006 {
		door := c.returnVillage[r.doorOffset]
		probe.floor, probe.x, probe.y = fishingOutskirts, door.x, door.y
	}
	if (!investing || plan.recovery) && plan.nextRoute == nil {
		if _, ready := w.residentNativeTrainingDestination(&probe); ready ||
			w.residentWalkingTrainingRoute(&probe, false, false) != nil {
			return residentAbuPractice{}, "已有可达的常规练级路线"
		}
	}
	area := w.game.Battle.AreaAt(plan.floor, plan.anchor.x, plan.anchor.y)
	probe.char.Level = pet.Level
	if area == nil || area.Index != plan.area || !w.residentTrainingAreaFits(&probe, area) &&
		(!plan.recovery || !w.residentTrainingAreaFitsWithExperience(&probe, area, 19, 10, 2)) {
		return residentAbuPractice{}, "目标层的原生遇敌区未通过战宠安全与经验检查"
	}
	return plan, ""
}

func (w *World) residentPetPracticeRoute(e *entity, pet *Pet) (int, *activities.NativeRoute) {
	r := e.aiActor.resident
	door := r.circuit.returnVillage[r.doorOffset]
	probe := *e
	probe.floor, probe.x, probe.y = fishingOutskirts, door.x, door.y
	if destination, ready := w.residentNativeTrainingDestination(&probe); ready && destination.floor != 10006 {
		return 0, nil
	}
	if route := w.residentWalkingTrainingRoute(&probe, false, false); route != nil && route.floor == 31401 {
		return 0, nil
	}
	bag, trained := *e.pets, *pet
	bag.Pets[bag.Battle] = &trained
	probe.pets = &bag
	// Loyalty grows with each native level, so a short stint can open a route
	// whose loyalty the pet misses (#523): remedy it instead of waiting.
	for trained.Level < min(pet.Level+residentPracticeLevels, petMaxLevel(pet)) {
		trained.Level++
		trained.addVariableAI(battle.AIFixPetLevelUp)
		if destination, ready := w.residentNativeTrainingDestination(&probe); ready && residentRouteNeedsPet(destination.script) {
			return trained.Level, destination.script
		}
	}
	return 0, nil
}

// residentPracticeLevels is how many native levels a practice stint may plan
// to open a route.
const residentPracticeLevels = 4

func (w *World) residentSeaLoyaltyPracticeTarget(e *entity, pet *Pet) int {
	loyalty := w.petLoyalty(e, pet)
	if loyalty < residentSafeBattleLoyalty ||
		loyalty >= residentSeaMinPetLoyalty || w.residentSeaPetSlot(e) >= 0 {
		return 0
	}
	sea := &residentDungeons[2]
	area := w.game.Battle.AreaAt(sea.floor, sea.hunt.x, sea.hunt.y)
	if area == nil || (!w.residentTrainingAreaFits(e, area) &&
		(e.char.Level < 52 || !w.residentTrainingAreaFitsWithin(e, area, 16, 30))) {
		return 0
	}
	known := e.aiActor.resident.training.known
	if w.residentRecentTrainingDanger(e, known[-sea.floor]) || w.residentRecentTrainingDanger(e, known[area.Index]) {
		return 0
	}
	abu := w.game.Battle.AreaAt(10006, residentAbuSixthHunt.x, residentAbuSixthHunt.y)
	character := *e
	probe := *pet
	for probe.Level < min(pet.Level+residentPracticeLevels, petMaxLevel(pet)) {
		// The pet must still earn useful XP through the whole stint.
		character.char.Level = probe.Level
		if !w.residentTrainingAreaFits(&character, abu) {
			break
		}
		probe.Level++
		probe.addVariableAI(battle.AIFixPetLevelUp)
		if w.petLoyalty(e, &probe) >= residentSeaMinPetLoyalty {
			return probe.Level
		}
	}
	return 0
}

// A higher-level owner can carry a young horse through Abu VI before the
// character's own expedition becomes a suitable place to raise it.
func (w *World) stepCampaignYearBeastTransport(e *entity) bool {
	r := e.aiActor.resident
	slot := w.residentCampaignYearBeast(e)
	if slot < 0 || r.script != nil || e.party != nil || e.busy() || residentHasFreight(e) || !w.residentBattlePetAvailable(e, slot) {
		return false
	}
	pet := e.pets.Pets[slot]
	if pet.Level < 20 || pet.Level >= e.char.Level || pet.HP*4 < w.petMaxHP(pet)*3 || w.petLoyalty(e, pet) < residentSafeBattleLoyalty {
		return false
	}
	floor := 10006
	if pet.Level >= 34 && w.residentSeaPetRouteReady(e, slot) && w.residentReadyForSea(e) {
		floor = 31401
	}
	// Once both can handle the next public training area, use a stop that
	// still awards useful experience to the owner as well as the pet.
	if floor == 31401 && pet.Level >= 58 {
		for _, candidate := range trainingTransportStops {
			if candidate.level != 58 {
				continue
			}
			landing, ok := w.trainingTransportLanding(candidate)
			if ok && w.trainingTransportTeamBlock(e, landing) == "" && w.residentTrainingSpotAllowed(residentWithBattlePet(e, slot), w.trainingTransportArea(landing)) {
				floor = landing.floor
			}
			break
		}
	}
	for _, stop := range trainingTransportStops {
		if stop.floor != floor {
			continue
		}
		landing, ok := w.trainingTransportLanding(stop)
		if !ok || w.trainingTransportTeamBlock(e, landing) != "" {
			return false
		}
		sample := r.training.known[stop.encounter]
		if w.residentRecentTrainingDanger(e, sample) || sample.Avoid && w.now().Before(sample.Until) {
			return false
		}
		switch {
		case e.floor == fishingOutskirts || (e.floor == 10006 || e.floor == 31401 || e.floor == 703) && e.floor != floor:
			if !w.returnHome(e) {
				return false
			}
			w.recordResidentTravel(e, "回记录点准备到"+stop.name+"带练年兽")
		case e.floor == r.circuit.homeFloor:
			if r.returning {
				return false
			}
			w.walkAIResident(e, r.circuit.leaveHome[r.doorOffset])
		case e.floor == fishingVillage || e.floor == floor:
			if r.returning {
				return false
			}
			if r.intent.Goal != "pet" {
				r.intent = residentIntent{Goal: "pet", Reason: "按年兽等级前往" + stop.name, Until: w.now().Add(4 * time.Minute)}
			}
			if e.pets.Battle != slot {
				r.previousBattlePet = w.petAt(e, e.pets.Battle)
				e.pets.Battle = slot
				w.petsChanged(e)
			}
			r.practicePet = pet
			if e.floor == fishingVillage {
				npc := w.fishingTrainingTransport()
				return npc != nil && w.stepResidentTrainingTransport(e, npc, landing)
			}
			e.aiActor.goal = "在" + stop.name + "带练" + pet.displayName()
			markResidentActivity(e, activityPetPractice)
			if !w.useResidentYearBeastExperienceBean(e) {
				w.walkResidentPracticeArea(e, aiWaypoint{x: landing.x, y: landing.y}, stop.encounter)
			}
		default:
			return false
		}
		return true
	}
	return false
}

func (w *World) practiceEnemiesWithin(e *entity, area *data.EncountArea, maxEnemyLevel int) bool {
	bd := w.game.Battle
	// Check the active group as well as the map, including event item gates.
	for i, id := range area.Groups {
		group := bd.Groups[id]
		if group == nil || area.GroupProbs[i] <= 0 ||
			group.AppearItem > 0 && !w.hasItem(e, group.AppearItem) || group.HideItem > 0 && w.hasItem(e, group.HideItem) {
			continue
		}
		for j, id := range group.Enemies {
			if enemy := bd.Enemies[id]; enemy != nil && group.Probs[j] > 0 && enemy.LvMax > maxEnemyLevel {
				return false
			}
		}
	}
	return true
}

// Keep the veteran in battle until the village NPC actually delivers us.
// At a camp only continue the same supervised trip, never swap in the wild.
func (w *World) residentMountCamp(e *entity, slot int) (trainingTransportStop, bool) {
	r, pet := e.aiActor.resident, w.petAt(e, slot)
	none := trainingTransportStop{}
	if pet == nil || pet.Level < 34 || pet.Level >= e.char.Level || !w.Rules.ShareExp || w.Rules.EncounterRate <= 0 ||
		w.game.Battle == nil || r.circuit == nil || r.circuit.villageFloor != fishingVillage || e.aiActor.owner != nil || e.party != nil || e.bus != nil ||
		r.returning || r.script != nil || r.sharedAssist != nil || e.assistTask != nil || r.abuPracticePet != nil ||
		r.trainingRoute != nil || r.nativeRouteID != "" || !w.residentTrainingTransportReady(e) ||
		!w.residentBattlePetAvailable(e, slot) || w.petLoyalty(e, pet) < residentSafeBattleLoyalty ||
		pet.LimitLevel != 0 || pet.EventPet || doctorRecruit(e, pet) || katanProspect(pet) || pet.TempNo >= 901 && pet.TempNo <= 904 ||
		!w.residentRaisedFromLevelOne(pet) || w.residentPetPracticeTarget(e, pet) <= pet.Level {
		return none, false
	}
	depart := e.floor == fishingVillage
	// Only keep a hurt trainee selected for immediate field care. Never
	// start another fight or a new trip below the departure threshold.
	if hp := w.petMaxHP(pet); pet.HP*4 < hp*3 && (depart || r.petChoiceRoom != nil || w.residentRecoverySlotFor(e, true, false, hp-pet.HP) < 0) {
		return none, false
	}
	if depart {
		v := w.petAt(e, e.pets.Battle)
		if r.practicePet != nil || slot == e.pets.Battle || !w.residentBattlePetAvailable(e, e.pets.Battle) || v.HP*2 < w.petMaxHP(v) ||
			e.busy() || w.now().Before(r.retryTrainingRoute) || w.fishingTrainingTransport() == nil {
			return none, false
		}
	} else if r.mountCampArea == 0 || pet != r.practicePet || slot != e.pets.Battle || r.previousBattlePet == nil {
		return none, false
	}
	team := residentWithBattlePet(e, slot)
	probe := *team
	probe.char.Level = pet.Level
	for i := len(trainingTransportStops) - 1; i >= 0; i-- {
		stop := trainingTransportStops[i]
		if stop.level > pet.Level || stop.level < 34 || !depart && (stop.encounter != r.mountCampArea || e.floor != stop.floor || r.trainingRide.last != stop.name) {
			continue
		}
		var landing trainingTransportStop
		var ok bool
		if depart {
			landing, ok = w.residentEligibleTrainingLanding(team, stop)
		} else {
			landing, ok = w.trainingTransportLanding(stop)
		}
		if !ok {
			continue
		}
		area := w.trainingTransportArea(landing)
		if !depart && (w.game.Battle.AreaAt(e.floor, e.x, e.y) != area || max(abs(e.x-landing.x), abs(e.y-landing.y)) > 5) {
			continue
		}
		if room := r.petChoiceRoom; room != nil && (room.pvp || room.npc != nil || room.onEnd != nil || room.practiceArea != area) {
			continue
		}
		// Evaluate XP at the pupil's level but keep the owner's real level
		// and the proposed battle pet for personal and shared loss records.
		if !w.residentTrainingAreaFitsStandard(&probe, area) || !w.practiceEnemiesWithin(team, area, pet.Level) ||
			!w.residentTrainingSpotSafe(team, area) || depart && w.residentTrainingTransportBlocked(e, landing) {
			continue
		}
		return landing, true
	}
	return none, false
}
