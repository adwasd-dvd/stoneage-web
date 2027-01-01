package world

import (
	"fmt"
	"slices"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

const genouQuestID = "genou-cave"

var genouRetryFloors = [...]int{11208, 11214}

// These are the two NPCEnemy contacts in the native Genou accept route,
// not the entry WarpMan, random encounters, or the later quest turn-in.
func genouRetryGuard(n *entity) int {
	if n == nil || n.npc == nil || n.npc.Function != "NPCEnemy" {
		return 0
	}
	switch {
	case n.floor == 11208 && slices.Contains(n.npc.Args, "file:100/sb_kbu.arg"):
		return n.floor
	case n.floor == 11214 && slices.Contains(n.npc.Args, "file:100/sb_kgi.arg"):
		return n.floor
	}
	return 0
}

// Private guard evidence; neither a ticket nor permission to buy one. Skill
// records an observed use, never a projection or an unused paid opportunity.
type genouGuardLoss struct {
	Life           int64                    `json:"life"`
	Rebirth        int                      `json:"rebirth,omitempty"`
	At             time.Time                `json:"at"`
	Build          residentTrainingLoadout  `json:"build"`
	PaidBuild      *residentTrainingLoadout `json:"paidBuild,omitempty"`
	Skill          int                      `json:"skill,omitempty"`
	TacticFarePaid bool                     `json:"tacticFarePaid,omitempty"`
	TacticSpent    bool                     `json:"tacticSpent,omitempty"`
}

func genouAcceptPending(e *entity) bool {
	return !e.eventNow(41) && !e.eventDone(41) && !e.eventNow(42) && !e.eventDone(42)
}

func (l genouGuardLoss) recent(life int64, rebirth int, now time.Time) bool {
	return l.Life == life && l.Rebirth == rebirth && !l.At.IsZero() && !now.Before(l.At) && now.Before(l.At.Add(residentScriptFailMemory))
}

// A real checkout may precede any guard contact or a win on an earlier floor.
// The checkout basis remains separate from actual guard outcomes.
// A lineup wound alone is not a checkout: it never sets the paid time or build.
type genouPaidBuild struct {
	serial, order uint64                                // latest real checkout, and the source of the overall build
	fences        [len(genouRetryFloors)]genouPaidFence // guard order at equal clock times
	life          int64
	rebirth       int
	at            time.Time
	build         residentTrainingLoadout
	injured       [PetSlots]genouPaidPet
	unmounted     [PetSlots]genouPaidPet
	restored      [PetSlots][PetSlots]genouPaidPair
	wounds        [PetSlots][PetSlots]genouMountWound
}

// This is the exact carried individual, not its slot, name or species.
// Record its own checkout-time build, never the best stats from several pets.
type genouPaidPet struct {
	order uint64
	pet   *Pet
	at    time.Time
	build residentTrainingLoadout
}

// A pair is one complete comparison from one checkout, not two role records
// that can be joined across purchases. The slots are only storage indices.
type genouPaidPair struct {
	order          uint64
	fighter, mount *Pet
	at             time.Time
	build          residentTrainingLoadout
}

// A witnessed lineup before settlement wrote an injury back to the pets.
// Do not infer a former rider from a wounded reserve found at a counter.
type genouMountWound struct {
	fighter, mount     *Pet
	at                 time.Time
	fighterHP, mountHP int // the HP written by this settlement; 0 means no witnessed injury
}

func (p *genouPaidBuild) restoredPair(e *entity, fighter, mount *Pet, now time.Time) genouPaidPair {
	if fighter == nil || mount == nil || fighter == mount || !p.sameLife(e) {
		return genouPaidPair{}
	}
	for i := range p.restored {
		for _, pair := range p.restored[i] {
			if pair.fighter == fighter && pair.mount == mount && recentGenouCheckout(pair.at, now) {
				return pair
			}
		}
	}
	return genouPaidPair{}
}

func (p *genouPaidBuild) sameLife(e *entity) bool {
	return p != nil && p.life == e.char.ID && p.rebirth == e.char.Trans
}

func recentGenouCheckout(at, now time.Time) bool {
	return !at.IsZero() && !now.Before(at) && now.Before(at.Add(residentScriptFailMemory))
}

func (p *genouPaidBuild) recent(e *entity, now time.Time) bool {
	return p.sameLife(e) && recentGenouCheckout(p.at, now)
}

func genouRecentPaidPet(entries *[PetSlots]genouPaidPet, pet *Pet, now time.Time) genouPaidPet {
	if pet != nil {
		for _, entry := range entries {
			if entry.pet == pet && recentGenouCheckout(entry.at, now) {
				return entry
			}
		}
	}
	return genouPaidPet{}
}

func (p *genouPaidBuild) injuredPet(e *entity, pet *Pet, now time.Time) genouPaidPet {
	if !p.sameLife(e) {
		return genouPaidPet{}
	}
	return genouRecentPaidPet(&p.injured, pet, now)
}

func (p *genouPaidBuild) injuredMount(e *entity, pet *Pet, now time.Time) genouPaidPet {
	if !p.sameLife(e) {
		return genouPaidPet{}
	}
	return genouRecentPaidPet(&p.unmounted, pet, now)
}

func (w *World) genouCheckoutInjuredPets(e *entity, paid *genouPaidBuild, now time.Time) (out [PetSlots]genouPaidPet) {
	if e.pets == nil {
		return out
	}
	for slot, pet := range e.pets.Pets {
		out[slot] = paid.injuredPet(e, pet, now)
		if pet == nil || slot == e.pets.Battle || pet.HP >= w.petMaxHP(pet) {
			continue
		}
		// Ignore only the injury for this comparison. A private copy with
		// positive HP lets the normal loadout check all other role gates.
		probe, bag, ready := *e, *e.pets, *pet
		ready.HP = max(1, pet.HP)
		probe.pets, bag.Battle, bag.Pets[slot] = &bag, slot, &ready
		if !w.residentBattlePetAvailable(&probe, slot) || w.petLoyalty(e, pet) < residentSafeBattleLoyalty {
			continue
		}
		build := w.residentTrainingLoadout(&probe)
		if previous := out[slot]; previous.pet == nil || build == previous.build || build.saferForPaidRetry(previous.build) {
			out[slot] = genouPaidPet{pet: pet, at: now, build: build}
		}
	}
	return out
}

// Compare the original mounted-capable lineup, not a new mount added by
// healing. Probe the original battle slot plus this exact rider on copies;
// never assign the same pet both roles or take the best stats across mounts.
func (w *World) genouCheckoutInjuredMounts(e *entity, paid *genouPaidBuild, now time.Time) (out [PetSlots]genouPaidPet) {
	if e.pets == nil {
		return out
	}
	for slot, pet := range e.pets.Pets {
		out[slot] = paid.injuredMount(e, pet, now)
	}
	if !w.genouMayCompareOnFootLineup(e) {
		return out
	}
	baseline := w.residentMountValue(e, nil)
	for slot, pet := range e.pets.Pets {
		if slot == e.pets.Battle || !w.genouCheckoutMountEligible(e, pet) {
			continue
		}
		maxHP := w.petMaxHP(pet)
		if pet.HP*10 >= maxHP*3 {
			continue
		}
		ready := *pet
		ready.HP = maxHP
		if w.residentMountValue(e, &ready) <= baseline {
			continue
		}
		probe, bag := *e, *e.pets
		probe.pets, bag.Ride, bag.Pets[slot] = &bag, slot, &ready
		build := w.residentTrainingLoadout(&probe)
		if previous := out[slot]; previous.pet == nil || build == previous.build || build.saferForPaidRetry(previous.build) {
			out[slot] = genouPaidPet{pet: pet, at: now, build: build}
		}
	}
	return out
}

func (w *World) genouMayCompareOnFootLineup(e *entity) bool {
	return e.pets.Ride < 0 && w.genouMayCompareLineup(e)
}

func (w *World) genouMayCompareLineup(e *entity) bool {
	if w.game.Ride == nil || e.char.Pig > 0 ||
		!w.residentBattlePetAvailable(e, e.pets.Battle) || e.assistOwnsLineup() || w.pendingScriptFormation(e) || e.busy() {
		return false
	}
	petFirst := w.aiActors != nil && w.aiActors.petFirstCampaign
	return !(petFirst && w.stoneCampaignOnFoot(e) || e.aiActor.goal == guardianHuntGoal && e.char.Trans == 0 &&
		w.residentSeeksRebirthGuardian(e) && w.guardianAvailableHere(e))
}

func (w *World) genouCheckoutMountEligible(e *entity, pet *Pet) bool {
	r := e.aiActor.resident
	petFirst := w.aiActors != nil && w.aiActors.petFirstCampaign
	return pet != nil && !pet.Away && pet.CommissionID == 0 &&
		!residentKeepsMarefia(pet) && !katanAtTarget(&e.char, pet) && !doctorRecruit(e, pet) &&
		!(petFirst && residentCampaignProfile(e) && pet == e.aiActor.mmTarget) &&
		!(r.practicePet != nil && r.previousBattlePet != nil && (pet == r.practicePet || pet == r.previousBattlePet)) &&
		w.rideInfo(e, pet) == "ok"
}

// The existing outcome hook runs before settleRide and settlePet. Start an
// episode only with a real solo pair. A later battle can add the other injury
// to that same pair while the first injury still stands; it cannot invent a
// pair from two pets that never fought together or extend the first deadline.
func (w *World) noteGenouMountWound(e *entity, ft *fight) {
	if w.aiActors == nil || !w.aiActors.adaptiveTraining || w.game.Ride == nil || e.pets == nil ||
		ft.b == nil || ft.room.pvp || ft.b.NoRisk || ft.b.DuelPointBattle || ft.pet != e.pets.Battle {
		return
	}
	fighter, rider := w.petAt(e, ft.pet), w.petAt(e, e.pets.Ride)
	player, active := ft.b.F[ft.slot], ft.b.F[ft.slot+5]
	if fighter == nil || fighter == rider || player == nil || active == nil || !w.residentBattlePetAvailable(e, ft.pet) {
		return
	}
	var fighterHP, mountHP int
	if maxHP := w.petMaxHP(fighter); fighter.HP*2 >= maxHP && active.HP*2 < maxHP {
		fighterHP = max(1, active.HP)
	}
	mounted := player.Ride != nil && w.genouCheckoutMountEligible(e, rider)
	if mounted {
		if maxHP := w.petMaxHP(rider); rider.HP*10 >= maxHP*3 && player.Ride.HP*10 < maxHP*3 {
			mountHP = max(1, player.Ride.HP)
		}
	}
	r, now := e.aiActor.resident, w.now()
	paid := r.genouPaid
	if !paid.sameLife(e) && (!mounted || fighterHP == 0 && mountHP == 0) {
		return
	}
	var next [PetSlots][PetSlots]genouMountWound
	if paid.sameLife(e) {
		for i := range paid.wounds {
			for _, wound := range paid.wounds[i] {
				wound = wound.remaining(now)
				if wound.at.IsZero() {
					continue
				}
				f := slices.Index(e.pets.Pets[:], wound.fighter)
				m := slices.Index(e.pets.Pets[:], wound.mount)
				if f < 0 || m < 0 {
					continue
				}
				if wound.mountHP != 0 && wound.fighterHP == 0 && wound.fighter == fighter && fighterHP != 0 {
					wound.fighterHP = fighterHP
				}
				if wound.fighterHP != 0 && wound.mountHP == 0 && mounted && wound.mount == rider && mountHP != 0 {
					wound.mountHP = mountHP
				}
				next[f][m] = wound
			}
		}
	}
	if mounted && (fighterHP != 0 || mountHP != 0) {
		entry := &next[ft.pet][e.pets.Ride]
		if entry.at.IsZero() {
			*entry = genouMountWound{fighter: fighter, mount: rider, at: now, fighterHP: fighterHP, mountHP: mountHP}
		}
	}
	if !paid.sameLife(e) {
		paid = &genouPaidBuild{life: e.char.ID, rebirth: e.char.Trans}
		r.genouPaid = paid
	}
	paid.wounds = next
}

// An HP change retires only that individual's wound. The same witnessed
// pair and its first deadline survive while either wound still matches.
func (wound genouMountWound) remaining(now time.Time) genouMountWound {
	if !recentGenouCheckout(wound.at, now) {
		return genouMountWound{}
	}
	if wound.fighterHP != 0 && wound.fighter.HP != wound.fighterHP {
		wound.fighterHP = 0
	}
	if wound.mountHP != 0 && wound.mount.HP != wound.mountHP {
		wound.mountHP = 0
	}
	if wound.fighterHP == 0 && wound.mountHP == 0 {
		return genouMountWound{}
	}
	return wound
}

// Whether an already-mounted substitute would be replaced in the next review
// is not a reason to omit a basis at checkout: after a fall, the ordinary
// selector can start from on foot instead. Compare the actual pair only if it
// is later re-formed; do not use the optional 108% review here.
func (w *World) genouMountedRestoration(e *entity, paid *genouPaidBuild, fighter, rider *Pet, now time.Time) bool {
	if !paid.sameLife(e) || !w.genouCheckoutMountEligible(e, rider) || rider.HP*10 >= w.petMaxHP(rider)*3 {
		return false
	}
	currentFighter, currentRider := w.petAt(e, e.pets.Battle), w.petAt(e, e.pets.Ride)
	if rider == currentFighter || rider == currentRider || !w.genouCheckoutMountEligible(e, currentRider) ||
		currentRider.HP*10 < w.petMaxHP(currentRider)*3 {
		return false
	}
	for i := range paid.wounds {
		for _, wound := range paid.wounds[i] {
			if wound.fighter != fighter || wound.mount != rider {
				continue
			}
			wound = wound.remaining(now)
			if wound.mountHP != 0 &&
				(fighter == currentFighter || fighter == currentRider || wound.fighterHP != 0 && fighter.HP*2 < w.petMaxHP(fighter)) {
				return true
			}
		}
	}
	return false
}

// Compare the same two individuals restored together, with checkout-time
// stats and eligibility. This covers an on-foot substitute or an observed
// wounded rider still replaced by another mount at checkout.
func (w *World) genouCheckoutRestoredPairs(e *entity, paid *genouPaidBuild, now time.Time) (out [PetSlots][PetSlots]genouPaidPair) {
	if e.pets == nil {
		return out
	}
	compare := w.genouMayCompareOnFootLineup(e)
	mounted := e.pets.Ride >= 0 && w.genouMayCompareLineup(e) && w.aiActors != nil && w.aiActors.adaptiveTraining &&
		(e.aiActor.resident.script == nil || !e.aiActor.resident.script.mountChosen)
	for fightSlot, fighter := range e.pets.Pets {
		if fighter == nil {
			continue
		}
		for rideSlot, rider := range e.pets.Pets {
			if rider == nil || fighter == rider {
				continue
			}
			prior := paid.restoredPair(e, fighter, rider, now)
			out[fightSlot][rideSlot] = prior
			// In the mounted case require a witnessed pair, not a healthy
			// reserve. Keep the existing separate on-foot checkout rule.
			mountedPair := mounted && w.genouMountedRestoration(e, paid, fighter, rider, now)
			onFootPair := compare && fightSlot != e.pets.Battle && fighter.HP < w.petMaxHP(fighter) &&
				(rideSlot == e.pets.Battle || rider.HP*10 < w.petMaxHP(rider)*3) && w.genouCheckoutMountEligible(e, rider)
			if !mountedPair && !onFootPair {
				continue
			}
			probe, bag, battleReady, rideReady := *e, *e.pets, *fighter, *rider
			battleReady.HP, rideReady.HP = w.petMaxHP(fighter), w.petMaxHP(rider)
			probe.pets, bag.Battle, bag.Ride = &bag, fightSlot, rideSlot
			bag.Pets[fightSlot], bag.Pets[rideSlot] = &battleReady, &rideReady
			if !w.residentBattlePetAvailable(&probe, fightSlot) || w.petLoyalty(e, fighter) < residentSafeBattleLoyalty ||
				w.residentMountValue(&probe, &rideReady) <= w.residentMountValue(&probe, nil) {
				continue
			}
			build := w.residentTrainingLoadout(&probe)
			if prior.mount == nil || build == prior.build || build.saferForPaidRetry(prior.build) {
				out[fightSlot][rideSlot] = genouPaidPair{fighter: fighter, mount: rider, at: now, build: build}
			}
		}
	}
	return out
}

func genouRetryResident(e *entity) bool { return isResident(e) && e.aiActor.owner == nil }

func (w *World) noteGenouGuardOutcome(e *entity, ft *fight, result string) {
	floor := genouRetryGuard(ft.room.npc)
	if !genouRetryResident(e) || len(ft.room.members) != 1 || !genouAcceptPending(e) {
		return
	}
	if floor == 0 {
		w.noteGenouMountWound(e, ft)
		return
	}
	r := e.aiActor.resident
	switch result {
	case "win":
		delete(r.genouGuardLosses, floor)
		if paid := r.genouPaid; paid.sameLife(e) {
			paid.fences[slices.Index(genouRetryFloors[:], floor)] = genouPaidFence{}
		}
	case "lose":
		if ft.initialTrainingLoadout == nil {
			return
		}
		if r.genouGuardLosses == nil {
			r.genouGuardLosses = make(map[int]genouGuardLoss, 2)
		}
		now := w.now()
		loss := genouGuardLoss{Life: e.char.ID, Rebirth: e.char.Trans, At: now, Build: *ft.initialTrainingLoadout, Skill: ft.genouUsedSkill}
		previous := r.genouGuardLosses[floor]
		if previous.recent(loss.Life, loss.Rebirth, now) {
			baseline := previous.Build
			if previous.PaidBuild != nil {
				baseline = *previous.PaidBuild
			}
			if !loss.Build.saferForPaidRetry(baseline) {
				// The lineup can weaken between checkout and the next opener.
				// Neither a weaker loss nor recovering the same lineup resets the bar.
				loss.Build = baseline
				loss.TacticSpent = previous.TacticSpent || previous.TacticFarePaid
				if previous.Skill == 541 {
					loss.Skill = 541 // a real use survives a later no-skill loss
				}
			}
		}
		// An actual defeat can inherit a stronger paid baseline even on the
		// first attempt or after victory removed the previous floor's loss.
		// Keep it in the existing loss record; do not synthesize a saved loss
		// just because somebody bought a ticket.
		if paid := r.genouPaid; paid.recent(e, now) && paid.build.saferForPaidRetry(loss.Build) {
			loss.Build = paid.build
		}
		r.genouGuardLosses[floor] = loss
		if paid := r.genouPaid; paid.sameLife(e) && paid.serial != 0 {
			paid.fences[slices.Index(genouRetryFloors[:], floor)] = genouPaidFence{At: now, Order: paid.serial}
		}
		if r.nativeRouteFees == nil {
			r.nativeRouteFees = make(map[string]time.Time)
		}
		until := now.Add(residentScriptDeathHold)
		if until.After(r.nativeRouteFees[genouDeathHoldKey]) {
			r.nativeRouteFees[genouDeathHoldKey] = until
		}
	}
}

func validGenouLosses(losses map[int]genouGuardLoss, life int64, rebirth int, now time.Time) map[int]genouGuardLoss {
	var out map[int]genouGuardLoss
	for _, floor := range genouRetryFloors {
		if loss := losses[floor]; loss.recent(life, rebirth, now) {
			if out == nil {
				out = make(map[int]genouGuardLoss, 2)
			}
			out[floor] = loss
		}
	}
	return out
}

// Called again immediately before committing a positive fare, never for
// held tickets or free travel. Advancing the clock or swapping back to the
// very lineup that lost is not an improvement.
func (w *World) genouPaidRetryBlock(e *entity) string {
	why, _ := w.genouPaidRetryQuote(e)
	return why
}

// A quote is read-only. It freezes the build used to qualify at checkout,
// separately from any tactic that only promises a different opener.
type genouFareBasis struct {
	tacticFloors, improvedFloors uint8
	build                        residentTrainingLoadout
	hasBuild                     bool
}

func (w *World) genouPaidRetryQuote(e *entity) (string, genouFareBasis) {
	var fare genouFareBasis
	if !genouRetryResident(e) {
		return "", fare
	}
	r, now := e.aiActor.resident, w.now()
	if now.Before(r.nativeRouteFees[genouDeathHoldKey]) {
		return "玄黄战败保护未结束，暂不补票或接回", fare
	}
	if !genouAcceptPending(e) {
		return "", fare
	}
	fare.hasBuild = e.pets != nil && w.residentBattlePetAvailable(e, e.pets.Battle)
	if fare.hasBuild {
		fare.build = w.residentTrainingLoadout(e)
	}
	paid := r.genouPaid
	var injured, remount genouPaidPet
	var restored genouPaidPair
	if fare.hasBuild {
		fighter, rider := w.petAt(e, e.pets.Battle), w.petAt(e, e.pets.Ride)
		injured = paid.injuredPet(e, fighter, now)
		remount = paid.injuredMount(e, rider, now)
		restored = paid.restoredPair(e, fighter, rider, now)
	}
	for i, floor := range genouRetryFloors {
		loss := r.genouGuardLosses[floor]
		if !loss.recent(e.char.ID, e.char.Trans, now) {
			continue
		}
		// The new checkout basis applies after a defeat, not between two
		// purchases for the same trip. Also check it when neither opening
		// is strictly stronger across all relevant stats.
		improvesPaid := !paid.recent(e, now) || !paid.beforeLoss(i, paid.order, paid.at, loss.At) || fare.build.saferForPaidRetry(paid.build)
		improvesInjured := injured.pet == nil || !paid.beforeLoss(i, injured.order, injured.at, loss.At) || fare.build.saferForPaidRetry(injured.build)
		improvesRemount := remount.pet == nil || !paid.beforeLoss(i, remount.order, remount.at, loss.At) || fare.build.saferForPaidRetry(remount.build)
		improvesRestored := restored.mount == nil || !paid.beforeLoss(i, restored.order, restored.at, loss.At) || fare.build.saferForPaidRetry(restored.build)
		if fare.hasBuild && improvesPaid && improvesInjured && improvesRemount && improvesRestored && fare.build.saferForPaidRetry(loss.Build) {
			fare.improvedFloors |= 1 << i
			continue
		}
		if !loss.TacticSpent && e.pets != nil && w.genouImprovedSkillRetry(e, floor, loss.Skill) {
			fare.tacticFloors |= 1 << i
			continue
		}
		return "玄黄曾以同等战力败给守护兽；先提升实际战力或换用经核对有效的技能，再买票", genouFareBasis{}
	}
	return "", fare
}

// Only after a successful positive checkout, before the item/save update.
// Both tickets for the same trip may still be prepared. The next defeat
// consumes this comparison basis; it is not a new loss or a battle command.
func (w *World) noteGenouPaidFare(e *entity, fare genouFareBasis) {
	if !genouRetryResident(e) || !genouAcceptPending(e) {
		return
	}
	r, now := e.aiActor.resident, w.now()
	paid := r.genouPaid
	next := genouPaidBuild{life: e.char.ID, rebirth: e.char.Trans,
		injured: w.genouCheckoutInjuredPets(e, paid, now), unmounted: w.genouCheckoutInjuredMounts(e, paid, now),
		restored: w.genouCheckoutRestoredPairs(e, paid, now)}
	if paid.sameLife(e) {
		next.serial, next.fences = paid.serial, paid.fences
		for i := range paid.wounds {
			for j, wound := range paid.wounds[i] {
				next.wounds[i][j] = wound.remaining(now)
			}
		}
	}
	next.serial++
	for i := range next.injured {
		if entry := &next.injured[i]; entry.pet != nil && entry.order == 0 {
			entry.order = next.serial
		}
		if entry := &next.unmounted[i]; entry.pet != nil && entry.order == 0 {
			entry.order = next.serial
		}
		for j := range next.restored[i] {
			if entry := &next.restored[i][j]; entry.mount != nil && entry.order == 0 {
				entry.order = next.serial
			}
		}
	}
	if paid.recent(e, now) {
		next.order, next.at, next.build = paid.order, paid.at, paid.build
	}
	if fare.hasBuild && (next.at.IsZero() || fare.build == next.build || fare.build.saferForPaidRetry(next.build)) {
		next.order, next.at, next.build = next.serial, now, fare.build
	}
	if !next.at.IsZero() || next.injured != ([PetSlots]genouPaidPet{}) || next.unmounted != ([PetSlots]genouPaidPet{}) ||
		next.restored != ([PetSlots][PetSlots]genouPaidPair{}) {
		r.genouPaid = &next
	}
	for i, floor := range genouRetryFloors {
		bit := uint8(1 << i)
		if (fare.tacticFloors|fare.improvedFloors)&bit == 0 {
			continue
		}
		loss := r.genouGuardLosses[floor]
		if fare.tacticFloors&bit != 0 {
			loss.TacticFarePaid = true
		}
		if fare.improvedFloors&bit != 0 && (loss.PaidBuild == nil || fare.build.saferForPaidRetry(*loss.PaidBuild)) {
			build := fare.build
			loss.PaidBuild = &build
		}
		r.genouGuardLosses[floor] = loss
	}
}

// Restrict the changed tactic to the known solo NPC encounter. Use the
// very same legality/benefit check in the read-only projection and combat.
func genouRetryPhysicalSkill(ft *fight, pet, foe *battle.Fighter) *data.Skill {
	if pet == nil || !pet.Alive() || pet.Loyalty < 70 || foe == nil || !foe.Alive() {
		return nil
	}
	for i, s := range pet.Skills {
		if s != nil && s.ID == 541 && villagePhysicalSkill(s) && pet.ForgottenSkillMask()&(1<<i) == 0 && worthwhilePhysicalTurn(ft, pet, foe, s) {
			return s
		}
	}
	return nil
}

func (w *World) genouBattleSkill(e *entity, ft *fight, pet *battle.Fighter, target int) *data.Skill {
	floor := genouRetryGuard(ft.room.npc)
	if floor == 0 || !genouRetryResident(e) || !w.aiActors.adaptiveTraining || len(ft.room.members) != 1 ||
		ft.b.Turn != 0 || ft.cmd == nil || ft.cmd.Kind != battle.Attack || ft.cmd.Skill != nil || ft.cmd.Target != target ||
		target < 0 || target >= len(ft.b.F) || !genouAcceptPending(e) {
		return nil
	}
	loss := e.aiActor.resident.genouGuardLosses[floor]
	if loss.Skill == 541 || !loss.recent(e.char.ID, e.char.Trans, w.now()) {
		return nil
	}
	return genouFinishingSkill(ft, pet, target)
}

// Compare the same safe first knockout in both the native command and the
// counterfactual. Count every enemy slot in the pressure, not just the target.
func genouFinishingSkill(ft *fight, pet *battle.Fighter, target int) *data.Skill {
	foe := ft.b.F[target]
	if !foe.Alive() || ft.slot < 0 || ft.slot >= len(ft.b.F) || !ft.b.F[ft.slot].Alive() {
		return nil
	}
	player := ft.b.F[ft.slot]
	s := genouRetryPhysicalSkill(ft, pet, foe)
	if s == nil || 9*min(player.NormalInitiative(), pet.NormalInitiative()) <= 10*foe.NormalInitiative() {
		return nil
	}
	ownerHit := ft.b.EstimateNormalHit(player, foe)
	stance := pet.EstimatePhysicalStance(s)
	if foe.HP <= ownerHit+ft.b.EstimateNormalHit(pet, foe) ||
		foe.HP > ownerHit+(ft.b.EstimateNormalHit(&stance, foe)/10)*7 ||
		residentConcentratedPressure(ft, player, -1)*2 >= player.HP ||
		residentConcentratedPressure(ft, &stance, -1)+residentConcentratedPressure(ft, pet, target) >= pet.HP {
		return nil
	}
	return s
}

// The original checkpoint remains a separate fact: losing a fight does not
// mint a checkpoint, and passing a projection does not resume or purchase.
func (w *World) genouResumeBid(bid residentBid) bool {
	genou := bid.Quest == genouQuestID
	if !genou && bid.Script != "" {
		p := w.aiActors.activityScripts[genouQuestID]
		genou = p != nil && p.ID == bid.Script
	}
	return genou
}

func (w *World) genouResumeCooling(e *entity, bid residentBid, now time.Time) bool {
	return w.genouResumeBid(bid) && now.Before(e.aiActor.resident.nativeRouteFees[genouDeathHoldKey])
}

func (w *World) genouResumeFareBlocked(e *entity, bid residentBid) bool {
	if !w.genouResumeBid(bid) {
		return false
	}
	p, ok := playerAssistPlan(playerQuestPrefix + genouQuestID)
	if !ok || e.floor != fishingVillage || !genouAcceptPending(e) {
		return false
	}
	// The native accept trip requires an outbound and a second held ticket.
	name := fmt.Sprintf("feather:%d", p.StartFeather)
	if w.residentQuestFeatherCount(e, name) >= 2 {
		return false
	}
	offer := w.residentFeatherOffer(e, e.floor, name, maxGold(e.char.Trans))
	return offer.shop != nil && offer.good.price > 0 && w.genouPaidRetryBlock(e) != ""
}

// Bind both the interpreter and native action. Coordinates are the existing
// checkpoint coordinates; no new route or purchase is inferred on reload.
type genouStepCheckpoint struct {
	Life        int64 `json:"life"`
	Stage       int   `json:"stage"`
	Flags       uint8
	Floor, To   int
	At          activities.Point
	Action, NPC string
}

func genouStepFlags(e *entity) uint8 {
	var flags uint8
	for i, event := range [...]int{4, 41, 42} {
		if e.eventNow(event) {
			flags |= 1 << (2 * i)
		}
		if e.eventDone(event) {
			flags |= 1 << (2*i + 1)
		}
	}
	return flags
}

func genouCheckpointStep(e *entity, p activities.Plan, step activities.Step) genouStepCheckpoint {
	t := step.Target
	return genouStepCheckpoint{Life: e.char.ID, Stage: activityStepNumber(p, step), Flags: genouStepFlags(e), Floor: t.Floor, To: t.To, At: t.At, Action: t.Action, NPC: t.NPC}
}
