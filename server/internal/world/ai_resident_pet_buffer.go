package world

import (
	"fmt"
	"slices"
	"time"
)

const residentPetBufferSlots = 2

// Only optional additions compete with the buffer. A directed hunt, an
// actual upgrade or a contract reward still has its own admission rules.
func (w *World) residentPetBufferAllows(e *entity) bool {
	free := e.pets.freeCount()
	if e.pets.Following != nil {
		free--
	}
	return free > residentPetBufferSlots
}

// A short walk, never a persisted authority to pay for a different roster.
type residentPetBufferTrip struct {
	sale    *residentBoxSale
	spare   [PetSlots]*Pet
	roster  [PetSlots]*Pet
	fee     int
	until   time.Time
	intent  residentIntent
	leaving bool
}

func (w *World) residentPetBufferIdle(e *entity) bool {
	if !isResident(e) || e.aiActor.entity != e || e.aiActor.owner != nil || e.pets == nil || e.inv == nil || e.busy() ||
		e.party != nil || e.bus != nil || e.window != nil || e.assistTask != nil || e.assistOffer != nil || e.follow != nil || e.pets.Following != nil {
		return false
	}
	r := e.aiActor.resident
	return r.circuit != nil && r.bagBuffer == nil && !w.belowEncounterHP(e, 50) && e.char.HP >= -1 &&
		r.startingTransfer == nil && r.freightAccount.ShuttleLegs == 0 && r.training.gateTransport.floor == 0 &&
		r.gateForageUntil.IsZero() && r.packedForage == nil && r.abuPracticePet == nil && r.shinkuSale == nil && !r.heroSaleExit &&
		len(r.assistWorkflow.legs) == 0 && r.decision.pending == nil && r.doctorOut == nil && r.doctorTraining == nil &&
		!r.intent.heroGate && r.intent.heroFallback == nil && r.intent.heroReload == nil && !r.returning && r.script == nil && r.sharedAssist == nil && r.scriptCheckpoint == nil &&
		r.trio == nil && r.followStorage == nil && r.captureStorage == nil && r.shinzoStorage == nil && r.rescueStorage == nil &&
		r.marlon == nil && r.marlonPrep == nil && r.stockTrip == nil && r.pendingSupply == nil && r.afterSupply == nil &&
		r.prepTrip == nil && r.spendRoom == nil && r.fusionTrip == nil && r.nativeRouteID == "" && r.doctorFirst == nil &&
		r.practicePet == nil && r.training.start.IsZero() && r.trainingRoute == nil && r.gateFare == nil &&
		(r.earnGoal == nil || !w.now().Before(r.earnGoal.Until)) && (r.workLedger == nil || r.workLedger.Resume == nil) &&
		r.intent.heroFeather == nil && r.intent.heroDeparture == nil && r.intent.heroRescue == nil && r.intent.heroTakeoff == nil &&
		r.intent.genou == nil && r.intent.genouReload == nil && w.residentTripCommitment(e) == ""
}

// Legacy Owner=0 is only eligible for reversible, personal storage. The
// market requires a matching owner and independent proof of surplus.
func (w *World) residentPetBufferSpare(e *entity, slot int) bool {
	if w.residentPetSlotProtected(e, slot) {
		return false
	}
	p, r := e.pets.Pets[slot], e.aiActor.resident
	// The native table assigns Rare=1 and Rare=2 to ordinary templates too.
	// Accept matching grades for reversible personal storage only, never a gift.
	if w.game.Battle == nil {
		return false
	}
	template := w.game.Battle.Temps[p.TempNo]
	if template == nil || p.Rare != template.Rare || p.Rare < 0 || p.Rare > 2 {
		return false
	}
	if p.Owner != 0 && p.Owner != e.char.ID || p.NameKey != nil && *p.NameKey != 0 || p.Trans != 0 || p.Fused != 0 || p.AutoSwap ||
		p.KatanCatch || katanProspect(p) || p.PrincessRecipient != 0 || p.KugaRecipient != 0 || p.HeroRecruit != 0 || p == e.assist.lockedRide ||
		p == r.doctorPet || p == r.katanClinicTrainee || p == e.aiActor.mmTarget || petIsMarefia(p) || residentHumanDragon(p.TempNo) ||
		len(captureNeeds[p.TempNo]) > 0 || p.TempNo >= 901 && p.TempNo <= 904 || w.residentKeepForPractice(e, p) || w.residentPetHealPower(p) > 0 {
		return false
	}
	bid := residentSelectedBid(r.intent)
	if p == bid.trainee || p == bid.trainingPets.ride || p == bid.trainingPets.battle || slices.Contains(bid.practiceGoals[:], p) {
		return false
	}
	if p.Level >= transMinLevel || !w.residentBattlePetAvailable(e, e.pets.Battle) {
		return false
	}
	main := e.pets.Pets[e.pets.Battle]
	return p.Level < main.Level && w.residentPetRoleValue(e, p)*2 < w.residentPetRoleValue(e, main) &&
		!w.residentPetInvestmentUpgrade(p, []*Pet{main})
}

// Re-evaluate the *same* contract after paying and removing these exact pets.
// Never displace a paid departure, an active script or another preparation.
func (w *World) residentPetBufferPlan(e *entity) (trip residentPetBufferTrip, idle bool) {
	r := e.aiActor.resident
	need := residentPetBufferSlots - e.pets.freeCount()
	bid := residentSelectedBid(r.intent)
	program := w.aiActors.scripts[bid.Script]
	if program == nil {
		program = w.aiActors.activityScripts[bid.Quest]
	}
	if w.now().Before(r.intent.Until) {
		if bid.fundedDispatch != nil || bid.shinzoStorage != nil || bid.practiceFeather != nil || bid.transfer != nil || bid.freightFiller != nil || bid.marefiaLeg != "" {
			return trip, false
		}
		if program != nil {
			need = program.Requirements().FreePetSlots - e.pets.freeCount()
			if need <= 0 || need > residentPetBufferSlots {
				return trip, false
			}
		} else if bid.Goal != "" && bid.Goal != "train" && bid.Goal != "explore" && !(bid.Goal == "forage" && r.training.gateLayover) {
			return trip, false
		}
	} else {
		program = nil
	}
	fee := petPoolCost(e)
	n := min(need, poolLimit(e)-len(e.pets.Pool), w.residentDiscretionaryGold(e)/fee)
	if program == nil && need == 2 && poolFree(e) >= 0 && w.residentDiscretionaryGold(e) < fee && w.residentLedgerMode() == residentLedgerOn {
		if sale := w.quoteResidentBoxSale(e); sale != nil {
			trip.sale = sale
			trip.spare[sale.slot] = e.pets.Pets[sale.slot]
			return trip, true
		}
	}
	if n <= 0 || w.residentPetStorageClerk(e) == nil {
		return trip, program == nil
	}
	probe, bag := *e, *e.pets
	probe.pets, probe.floor = &bag, r.circuit.villageFloor
	for range n {
		chosen := -1
		for i, p := range bag.Pets {
			if p != nil && w.residentPetBufferSpare(e, i) && (chosen < 0 || p.Level < bag.Pets[chosen].Level) {
				chosen = i
			}
		}
		if chosen < 0 {
			break
		}
		trip.spare[chosen], bag.Pets[chosen] = bag.Pets[chosen], nil
		probe.char.Gold -= fee
	}
	if program != nil && (w.residentDiscretionaryGold(&probe) < program.Requirements().Gold || len(w.scriptShortfalls(&probe, program)) != 0) {
		return residentPetBufferTrip{}, false
	}
	return trip, program == nil
}

func (w *World) stepResidentPetBuffer(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	t := r.petBuffer
	if !w.aiActors.adaptiveTraining || !w.residentPetBufferIdle(e) || e.floor != r.circuit.villageFloor && e.floor != r.circuit.petShopFloor {
		r.petBuffer = nil
		return false
	}
	c := r.circuit
	if t == nil && (e.pets.freeCount() >= residentPetBufferSlots || now.Before(r.nextBackupStorage) || e.floor != c.villageFloor) {
		return false
	}
	plan, idle := w.residentPetBufferPlan(e)
	if t == nil {
		if plan.spare == [PetSlots]*Pet{} {
			if idle && (poolFree(e) < 0 || w.residentDiscretionaryGold(e) < petPoolCost(e)) {
				return w.giveResidentSparePet(e)
			}
			return false
		}
		t = &plan
		t.roster = e.pets.Pets
		t.fee, t.until, t.intent = petPoolCost(e), now.Add(3*time.Minute), r.intent
		if now.Before(r.intent.Until) && r.intent.Until.Before(t.until) {
			t.until = r.intent.Until
		}
		r.petBuffer = t
	}
	if !t.leaving && (!now.Before(t.until) || t.intent != r.intent || t.fee != petPoolCost(e) || t.roster != e.pets.Pets || t.spare != plan.spare || !sameBoxSale(t.sale, plan.sale)) {
		t.leaving = true
		r.nextBackupStorage = now.Add(5 * time.Minute)
	}
	if t.leaving || t.spare == [PetSlots]*Pet{} {
		if e.floor == c.petShopFloor && now.Before(t.until.Add(time.Minute)) {
			w.walkAIResident(e, c.leavePetShop[r.doorOffset])
			return true
		}
		r.petBuffer = nil
		return w.resumeAfterPetStorage(e, t)
	}
	if t.sale != nil {
		return w.stepResidentBoxSale(e, t)
	}
	for i, p := range t.spare {
		if p == nil {
			continue
		}
		e.aiActor.goal = "去宠物店寄放闲置宠物"
		before := e.char.Gold
		stored, why := w.residentPetPoolStep(e, i)
		if why != "" {
			t.leaving = true
			r.nextBackupStorage = now.Add(5 * time.Minute)
			return true
		}
		if stored {
			if r.freshCapture == p {
				r.freshCapture = nil
			}
			t.spare[i], t.roster[i] = nil, nil
			w.recordAIProfile(e.aiActor, "寄放宠物", fmt.Sprintf("为任务预留宠位，寄放%s，实付 %d 石币", p.displayName(), before-e.char.Gold))
			w.saveAIActor(e)
		}
		return true
	}
	return false
}

// Give only a verified inferior duplicate to an adjacent resident who can
// use it, cannot afford the offer and still has two slots after accepting.
// Zero-price settlement uses the same atomic two-profile save as pet sales.
func (w *World) giveResidentSparePet(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if now.Before(r.nextPetMarket) || e.fs&fsTrade == 0 || e.hidden() {
		return false
	}
	offer := w.residentPetMarketOffer(e)
	if offer == nil || offer.pet.Level >= 10 || offer.pet.Rare != 0 || !w.residentPetBufferSpare(e, offer.slot) || w.game.Battle.Temps[offer.pet.TempNo].Rare != 0 {
		return false
	}
	p := offer.pet
	duplicate := w.residentSpareCatch(e, offer.slot)
	for _, q := range e.pets.Pets {
		if q == nil || q == p || q.TempNo != p.TempNo || q.Level < p.Level || q.Owner != e.char.ID || q.Skills != p.Skills ||
			q.HP <= 0 || q.Away || q.Guard || q.EventPet || q.CommissionID != 0 || q.Slot < p.Slot || !measuredResidentGrowth(q) {
			continue
		}
		candidate, keeper := w.petExt(p), w.petExt(q)
		if len(candidate.Real) == 4 && len(keeper.Real) == 4 && w.residentPetRoleValue(e, q) > w.residentPetRoleValue(e, p) {
			safe := true
			for i, v := range candidate.Real {
				if v > keeper.Real[i] {
					safe = false
				}
			}
			duplicate = duplicate || safe
		}
	}
	if !duplicate {
		return false
	}
	gift := *offer
	gift.price = 0
	var peer *entity
	for _, other := range w.floors[e.floor] {
		if other == e || !isResident(other) || other.hidden() || other.fs&fsTrade == 0 || chebyshev(other, e) > 1 ||
			!w.residentPetBufferIdle(other) || !aiTradePartners(other, e) || other.aiActor.resident.petBuffer != nil ||
			w.residentIntakeRoom(other).pets <= residentPetBufferSlots || w.residentFusionWantsParent(other, p) ||
			now.Before(other.aiActor.resident.intent.Until) && other.aiActor.resident.intent.Goal != "" ||
			!w.residentPetWorthBuying(other, &gift) {
			continue
		}
		if w.residentPetWorthBuying(other, offer) {
			return false
		} // leave a paying customer to the actual market
		if w.residentDiscretionaryGold(other) < offer.price && (r.disposition.Sociability >= 3 || r.familiarity(other.aiActor.key) >= 2) &&
			(peer == nil || other.id < peer.id) {
			peer = other
		}
	}
	if peer == nil || !w.tradeResidentPetOffer(peer, e, &gift) {
		return false
	}
	if r.freshCapture == p {
		r.freshCapture = nil
	}
	r.nextPetMarket = now.Add(3 * time.Minute)
	e.aiActor.goal, peer.aiActor.goal = "转赠闲置幼宠", "获赠适合培养的幼宠"
	return true
}
