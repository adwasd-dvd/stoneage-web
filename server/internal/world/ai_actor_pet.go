package world

import (
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

// Simulated players can display their active battle pet while walking. The
// visible entity is not a dropped pet; its owner retains the pet in the bag.
func (e *entity) isAIActorPet() bool {
	return e.kind == "pet" && e.ground == nil
}

func chooseAIActorBattlePet(bag *petBag, resident bool, owner *store.Character) {
	available := func(i int) bool {
		if i < 0 || i >= PetSlots || i == bag.Ride {
			return false
		}
		p := bag.Pets[i]
		return p != nil && p.CommissionID == 0 && !p.Away && p.HP > 0 && (!resident || !residentKeepsMarefia(p) && !katanAtTarget(owner, p))
	}
	if available(bag.Battle) {
		return
	}
	bag.Battle = -1
	for i := range bag.Pets {
		if available(i) {
			bag.Battle = i
			return
		}
	}
}

func (w *World) restoreResidentPetHealth(char store.Character, bag *petBag) {
	e := &entity{char: char, inv: parseInventory(char.Items), pets: bag}
	restore := func(p *Pet) {
		if p == nil || p.Away {
			return
		}
		p.HP = w.petMaxHP(p)
		p.VariableAI = 0
		p.addVariableAI((100 - w.petLoyalty(e, p)) * 100)
	}
	for _, p := range bag.Pets {
		restore(p)
	}
	for _, p := range bag.Pool {
		restore(p)
	}
}

func (w *World) removeAIActorPet(e *entity) {
	if p := e.aiActor; p != nil && p.petFollower != nil {
		w.removeFromFloor(p.petFollower)
		p.petFollower = nil
	}
}

func (w *World) syncAIActorPet(e *entity) {
	p := e.aiActor
	if p == nil {
		return
	}
	if p.resident != nil || e.fight != nil || w.floors[e.floor][e.id] != e {
		w.removeAIActorPet(e)
		return
	}
	chooseAIActorBattlePet(e.pets, p.resident != nil, &e.char)
	if e.pets.Battle < 0 {
		w.removeAIActorPet(e)
		return
	}
	pet := e.pets.Pets[e.pets.Battle]
	o := p.petFollower
	if o != nil && o.floor == e.floor && o.sprite == w.petSprite(pet) && o.name == pet.displayName() && o.level == pet.Level {
		return
	}
	w.removeAIActorPet(e)
	for i := range MOVE {
		offset := MOVE[(e.dir+4+i)%len(MOVE)]
		x, y := e.x+offset[0], e.y+offset[1]
		if !w.aiWalkable(e.floor, x, y) {
			continue
		}
		w.groundSeq++
		o = &entity{id: groundIDBase + w.groundSeq, kind: "pet", name: pet.displayName(), sprite: w.petSprite(pet),
			level: pet.Level, floor: e.floor, x: x, y: y, dir: e.dir}
		p.petFollower = o
		w.addToFloor(o)
		w.announce(o)
		return
	}
}

func (w *World) stepAIActorPet(e *entity) {
	w.syncAIActorPet(e)
	if o := e.aiActor.petFollower; o != nil {
		// Rejoin the owner on a legal tile after getting left behind by a corner.
		if chebyshev(e, o) > 4 {
			w.removeAIActorPet(e)
			w.syncAIActorPet(e)
			return
		}
		w.moveFollowingPet(e, o)
	}
}

// Restore the normal new-character charm that early AI profiles omitted.
// The roster starts with trained pets; afterwards loyalty changes through
// the ordinary battle, feeding and level-up rules.
func (w *World) initializeAIActorPetCare(profile *aiActorProfile, bag *petBag, withMount bool) {
	profile.char.Charm = min(100, profile.char.Charm+data.InitialCharm)
	e := &entity{char: profile.char, inv: parseInventory(profile.char.Items), pets: bag}
	chooseAIActorBattlePet(bag, profile.resident != nil, &profile.char)
	if i := bag.Battle; i >= 0 {
		if p := bag.Pets[i]; w.petLoyalty(e, p) < 85 {
			p.addVariableAI((85 - w.petLoyalty(e, p)) * 100)
		}
	}
	if withMount && bag.Battle >= 0 && w.game.Ride != nil && w.game.Battle != nil {
		var chosen *Pet
		for i, p := range bag.Pets {
			if i != bag.Battle && p != nil && !p.Away && w.mountSprite(e, w.petSprite(p)) != 0 {
				chosen = p
				break
			}
		}
		if chosen == nil {
			if slot, enemyID := bag.free(), w.aiActorMountEnemy(e); slot >= 0 && enemyID > 0 {
				chosen = parsePets(w.StarterPetBag(enemyID, profile.char.ID)).Pets[0]
				bag.Pets[slot] = chosen
				w.recordAIProfile(profile, "初始配置", "发放测试骑宠 "+chosen.Name)
			}
		}
		if chosen != nil {
			chosen.addVariableAI((100 - w.petLoyalty(e, chosen)) * 100)
		}
	}
	profile.petCareInitialized = true
}

func (w *World) aiActorMountEnemy(e *entity) int {
	compatible := make(map[int]bool)
	for _, sprite := range w.game.Ride.CommonPets {
		if w.mountSprite(e, sprite) != 0 {
			compatible[sprite] = true
		}
	}
	best := 0
	for id, enemy := range w.game.Battle.Enemies {
		temp := w.game.Battle.Temps[enemy.TempNo]
		if id > 0 && (best == 0 || id < best) && enemy.LvMin <= 1 && enemy.LvMax >= 1 && temp != nil && compatible[temp.Image] {
			best = id
		}
	}
	return best
}

func (w *World) maintainAIActorMount(e *entity) {
	if e.assistOwnsLineup() || w.pendingScriptFormation(e) {
		return
	}
	if w.game.Ride == nil || e.busy() {
		return
	}
	r := e.aiActor.resident
	if w.aiActors != nil && w.aiActors.petFirstCampaign && w.stoneCampaignOnFoot(e) {
		if e.pets.Ride >= 0 {
			w.dismount(e)
			w.petsChanged(e)
		}
		return
	}
	// Keep the on-foot hunt selected by approachResidentRebirth between rolls.
	if e.aiActor.goal == guardianHuntGoal && e.char.Trans == 0 && e.pets.Ride < 0 &&
		w.residentSeeksRebirthGuardian(e) && w.guardianAvailableHere(e) {
		return
	}
	keepMarefia := r != nil
	// The script can pin a battle pet (or no pet) while leaving the mount free.
	battleLocked := r != nil && r.script != nil && r.script.battleChosen
	chooseBattle := !battleLocked && (!keepMarefia || !w.aiActors.adaptiveTraining)
	if chooseBattle {
		chooseAIActorBattlePet(e.pets, keepMarefia, &e.char)
	}
	canRide := func(p *Pet) bool {
		if w.aiActors != nil && w.aiActors.petFirstCampaign && residentCampaignProfile(e) && p == e.aiActor.mmTarget {
			return false
		}
		// Mount selection runs before battle-pet restoration. Reserve both
		// members of the supervised pair until the veteran can return.
		if r := e.aiActor.resident; r != nil && r.practicePet != nil && r.previousBattlePet != nil && (p == r.previousBattlePet || p == r.practicePet) {
			return false
		}
		return p != nil && p.CommissionID == 0 && !p.Away && (!keepMarefia || !residentKeepsMarefia(p) && !katanAtTarget(&e.char, p)) &&
			p.HP*10 >= w.petMaxHP(p)*3 && e.char.Pig <= 0 && w.rideInfo(e, p) == "ok"
	}
	dismounted := false
	current := e.pets.Ride
	if current >= 0 {
		if e.pets.Battle >= 0 && canRide(e.pets.Pets[current]) {
			if !keepMarefia || !w.aiActors.adaptiveTraining {
				return
			}
			r, now := e.aiActor.resident, w.now()
			// This branch is an optional comparison, not the invalid-mount
			// path below. Leave the review due once the return is over.
			if now.Before(r.nextMountReview) || w.deferHeroBagClinicLineupReview(e) {
				return
			}
			r.nextMountReview = now.Add(30 * time.Second)
		} else {
			w.dismount(e)
			dismounted = true
			current = -1
			if chooseBattle {
				chooseAIActorBattlePet(e.pets, keepMarefia, &e.char)
			}
		}
	}
	best, mountValue := -1, 0
	if keepMarefia {
		mountValue = w.residentMountValue(e, nil)
	}
	baseline := mountValue
	if current >= 0 {
		baseline = w.residentMountValue(e, e.pets.Pets[current])
		// Keep the current assignment when the estimated difference is small.
		if mountValue*100 < baseline*108 {
			best, mountValue = current, baseline
		}
	}
	if e.pets.Battle >= 0 {
		for i, pet := range e.pets.Pets {
			if i == current || i == e.pets.Battle || doctorRecruit(e, pet) || !canRide(pet) {
				continue
			}
			value := pet.Dex
			if keepMarefia {
				value = w.residentMountValue(e, pet)
				if current >= 0 && value*100 < baseline*108 {
					continue
				}
			}
			if !keepMarefia && best < 0 || value > mountValue {
				best, mountValue = i, value
			}
		}
	}
	if current >= 0 && best == current {
		return
	}
	if current >= 0 && best < 0 {
		w.dismount(e)
		w.petsChanged(e)
		w.recordAIProfile(e.aiActor, "骑乘", "比较原生攻防敏和剩余分伤续航后改为步战")
		return
	}
	if best >= 0 {
		w.setMountedPet(e, best)
		if keepMarefia {
			w.recordResidentMountBuild(e)
		}
	} else if keepMarefia && !battleLocked && w.tryResidentMountWithBackup(e, canRide) {
		return
	} else if dismounted {
		w.petsChanged(e)
	}
}

func (w *World) tryResidentMountWithBackup(e *entity, canRide func(*Pet) bool) bool {
	active := e.pets.Battle
	mount := w.petAt(e, active)
	if !canRide(mount) {
		return false
	}
	if w.residentMountValue(e, mount) <= w.residentMountValue(e, nil) {
		return false
	}
	best, backup := 0, -1
	for i, pet := range e.pets.Pets {
		if i == active || !w.residentBattlePetAvailable(e, i) ||
			pet.HP*2 < w.petMaxHP(pet) || w.petLoyalty(e, pet) < 70 {
			continue
		}
		if score := w.residentBattlePetValue(e, pet); score > best {
			best, backup = score, i
		}
	}
	if backup < 0 || best*100 < w.residentBattlePetValue(e, mount)*65 {
		return false
	}
	e.pets.Battle = backup
	w.recordAIProfile(e.aiActor, "骑乘", "骑上"+mount.displayName()+"，由"+e.pets.Pets[backup].displayName()+"出战")
	w.setMountedPet(e, active)
	w.recordResidentMountBuild(e)
	return true
}
