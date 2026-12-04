package world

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
