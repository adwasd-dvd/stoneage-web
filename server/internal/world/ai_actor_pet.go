package world

import "sa/server/internal/data"

// Simulated players can display their active battle pet while walking. The
// visible entity is not a dropped pet; its owner retains the pet in the bag.
func (e *entity) isAIActorPet() bool {
	return e.kind == "pet" && e.ground == nil
}

func chooseAIActorBattlePet(bag *petBag) {
	available := func(i int) bool {
		if i < 0 || i >= PetSlots || i == bag.Ride {
			return false
		}
		p := bag.Pets[i]
		return p != nil && !p.Away && p.HP > 0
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
	if e.fight != nil || w.floors[e.floor][e.id] != e {
		w.removeAIActorPet(e)
		return
	}
	chooseAIActorBattlePet(e.pets)
	if e.pets.Battle < 0 {
		w.removeAIActorPet(e)
		return
	}
	pet := e.pets.Pets[e.pets.Battle]
	o := p.petFollower
	if o != nil && o.floor == e.floor && o.sprite == pet.Sprite && o.name == pet.displayName() && o.level == pet.Level {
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
		o = &entity{id: groundIDBase + w.groundSeq, kind: "pet", name: pet.displayName(), sprite: pet.Sprite,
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
	chooseAIActorBattlePet(bag)
	if i := bag.Battle; i >= 0 {
		if p := bag.Pets[i]; w.petLoyalty(e, p) < 85 {
			p.addVariableAI((85 - w.petLoyalty(e, p)) * 100)
		}
	}
	if withMount && bag.Battle >= 0 && w.game.Ride != nil && w.game.Battle != nil {
		var chosen *Pet
		for i, p := range bag.Pets {
			if i != bag.Battle && p != nil && !p.Away && p.Trans == 0 && w.mountSprite(e, p.Sprite) != 0 {
				chosen = p
				break
			}
		}
		if chosen == nil {
			if slot, enemyID := bag.free(), w.aiActorMountEnemy(e); slot >= 0 && enemyID > 0 {
				chosen = parsePets(w.StarterPetBag(enemyID, profile.char.ID)).Pets[0]
				bag.Pets[slot] = chosen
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
	if w.game.Ride == nil || e.busy() {
		return
	}
	chooseAIActorBattlePet(e.pets)
	canRide := func(p *Pet) bool {
		return p != nil && !p.Away && p.HP*10 >= w.petMaxHP(p)*3 && e.char.Pig <= 0 && w.rideInfo(e, p) == "ok"
	}
	dismounted := false
	if slot := e.pets.Ride; slot >= 0 {
		if e.pets.Battle >= 0 && canRide(e.pets.Pets[slot]) {
			return
		}
		w.dismount(e)
		dismounted = true
		chooseAIActorBattlePet(e.pets)
	}
	best := -1
	if e.pets.Battle >= 0 {
		for i, pet := range e.pets.Pets {
			if i != e.pets.Battle && canRide(pet) &&
				(best < 0 || pet.Dex > e.pets.Pets[best].Dex) {
				best = i
			}
		}
	}
	if best >= 0 {
		w.setMountedPet(e, best)
	} else if dismounted {
		w.petsChanged(e)
	}
}
