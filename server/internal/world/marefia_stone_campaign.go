package world

import (
	"fmt"
	"slices"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// EnableMMRejectedNecklaceCleanup opts the MM experiment into destroying
// unusable mixed rolls. This is never restored from resident saves.
func (w *World) EnableMMRejectedNecklaceCleanup() {
	if a := w.aiActors; a != nil && a.fixedLevelingCampaign && a.petFirstCampaign {
		a.mmDiscardRejected = true
	}
}

// The explicit simulation campaign parks its only MM at 70. A normal
// resident still reserves its last stone and keeps every rejected necklace.
func (w *World) stoneCampaignPet(e *entity) *Pet {
	if e == nil || e.busy() {
		return nil
	}
	return w.stoneCampaignTrainee(e)
}

func (w *World) stoneCampaignTrainee(e *entity) *Pet {
	if w.aiActors == nil || !isResident(e) || !w.aiActors.petFirstCampaign || !w.aiActors.adaptiveTraining || !residentCampaignProfile(e) ||
		e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" || e.pets == nil || e.inv == nil ||
		e.party != nil || e.bus != nil || e.follow != nil || e.window != nil || e.assistTask != nil ||
		residentHasFreight(e) || e.char.Trans != 0 || e.eventNow(71) || !e.eventDone(4) || !e.eventDone(69) || !e.eventDone(70) ||
		kingGateIncomplete(e) || !w.hasItem(e, 19624) {
		return nil
	}
	_, m, why := journeyPet(e)
	if why != "" || m == nil || m.TempNo != transPetRebel || m.incubating() || m.Level < 70 || m.Level >= 74 || !w.needsCampaignStones(e, m) {
		return nil
	}
	return m
}

// A stone already carried for an unfinished attribute is work in
// progress. An optional pet exchange must not interrupt socketing or
// take the escort's slot when the resident returns with a full bag.
func (w *World) mmPendingStone(e *entity) bool {
	m := w.stoneCampaignTrainee(e)
	if m == nil || (!e.aiActor.mmCareOnly && (e.aiActor.mmTarget == nil || e.aiActor.mmBinding.resolve(e) != e.aiActor.mmTarget)) {
		return false
	}
	for _, f := range MarefiaStoneReferences() {
		h := mmHunts[f.Script]
		if m.Alloc[h.stat] < 50 && w.hasItem(e, h.Item) && !residentReservesQuestItem(e, h.Item) {
			return true
		}
	}
	return false
}

// Keep the mount out of stationary hunts. A fallen mount counts as
// a pet casualty even when the active escort and rider remain healthy.
func (w *World) stoneCampaignOnFoot(e *entity) bool {
	m := w.stoneCampaignPet(e)
	if m == nil {
		return false
	}
	h := w.stoneCampaignTarget(e, m)
	if e.floor != h.Floor || e.x != h.X || e.y != h.Y {
		return false
	}
	r := e.aiActor.resident
	return (r.script == nil || r.script.entryID == h.Script) && r.sharedAssist == nil && !r.returning && r.scriptCheckpoint == nil
}

// The first loss sends the hunter home. Do not expose another pet to
// the same area during the normal repeat-loss observation window.
func (w *World) stonePetRest(e *entity, area *data.EncountArea) bool {
	if area == nil {
		return false
	}
	last := e.aiActor.resident.training.known[area.Index].PetDownAt
	return !last.IsZero() && !w.now().After(last.Add(residentPetLossWindow))
}

// The ordinary solo escape rules have already excluded scripted battles
// and no-escape floors. Recognize the species by its displayed name alone.
// An armed escort can retreat from oversized packs. Never inspect drops.
func (w *World) skipStoneEncounter(e *entity, ft *fight) bool {
	if w.aiActors == nil || !w.aiActors.petFirstCampaign || ft.b == nil || ft != e.fight ||
		len(ft.room.members) != 1 || ft.room.practiceArea == nil || w.game.Battle == nil {
		return false
	}
	m := w.stoneCampaignTrainee(e)
	if m == nil {
		return false
	}
	h := w.stoneCampaignTarget(e, m)
	if h.Floor != e.floor || h.X != e.x || h.Y != e.y || ft.room.practiceArea != w.game.Battle.AreaAt(e.floor, e.x, e.y) {
		return false
	}
	r := e.aiActor.resident
	if r.sharedAssist != nil || r.returning || r.scriptCheckpoint != nil {
		return false
	}
	if run := r.script; run != nil {
		if run.entryID != h.Script || run.arrival == nil || !run.arrival.at(e) {
			return false
		}
	} else if e.assist.nextEncounter.IsZero() {
		return false
	}
	en := w.game.Battle.Enemies[h.Enemy]
	if en == nil || w.game.Battle.Temps[en.TempNo] == nil {
		return false
	}
	want := w.game.Battle.Temps[en.TempNo].Name
	seen, carrier, count := false, false, 0
	for _, foe := range ft.b.F {
		if foe != nil && foe.Enemy() {
			if foe.Name == "" {
				return false
			}
			count++
			carrier = carrier || foe.Name == want
			seen = true
		}
	}
	if carrier {
		if h.Item == 19627 {
			escort := ft.b.F[ft.slot+5]
			player := ft.b.F[ft.slot]
			if player != nil && e.char.Level == MaxLevel && e.aiActor.mmTarget != nil {
				if !escort.Alive() || player.HP*2 < player.MaxHP || escort.HP*3 < escort.MaxHP {
					return true
				}
				// A pair is worthwhile only with the designated escort and
				// free party recovery. Larger groups still cost too much.
				return count > 1 && (count != 2 || !w.mmHunterGuard(e, ft))
			}
		}
		return count > 3 && w.mmHunterGuard(e, ft)
	}
	return seen
}

// Native king/event69_7 checks for all growth necklaces before any
// exchange. An old roll is a reason to wait, never permission to discard.
func holdsGrowthNecklace(inv *inventory) bool {
	for _, it := range inv {
		if it != nil && (it.ID >= 19629 && it.ID <= 19632 || it.ID >= 19672 && it.ID <= 19687) {
			return true
		}
	}
	return false
}

// Only the reward of this synchronous exchange may be discarded. Verify
// that exactly one stone left and one new mixed necklace took its place
// (possibly in a different free slot). Reject any ambiguous inventory delta.
func (w *World) rejectStoneRoll(e *entity, m *Pet, stone int, before inventory) {
	w.finishStoneRoll(e, m, stone, before, false)
}

func (w *World) finishStoneRoll(e *entity, m *Pet, stone int, before inventory, unblock bool) {
	a := w.aiActors
	if a == nil || !a.mmDiscardRejected || !a.fixedLevelingCampaign || m == nil || w.stoneCampaignPet(e) != m ||
		stone < 19625 || stone > 19628 || holdsGrowthNecklace(&before) {
		return
	}
	first := 19672 + (stone-19625)*4
	spent, slot := false, -1
	for i, old := range before {
		it := e.inv[i]
		if it == old {
			continue
		}
		if i < data.EquipSlots {
			return
		}
		if old != nil {
			if spent || old.ID != stone || old.count() != 1 || old.QuestReward || old.Merged {
				return
			}
			spent = true
		}
		if it != nil {
			if slot >= 0 || (it.ID < first || it.ID >= first+4) && !(unblock && it.ID == stone+4) {
				return
			}
			slot = i
		}
	}
	if !spent || slot < 0 {
		return
	}
	it := e.inv[slot]
	d := w.itemDef(it)
	if d == nil || d.Type != data.ItemOther || d.UseFunc != "ITEM_useOtherEditBase" || !d.VanishDrop ||
		d.CanPetMail || d.CanMergeFrom || w.residentProtectedItem(d) || residentReservesQuestItem(e, it.ID) ||
		*it != (Item{ID: it.ID, Mods: it.Mods, Pile: 1, Dur: durStart(d)}) || necklaceChange(m, it).safeGain() > 0 {
		return
	}
	if it.ID == stone+4 {
		// A synthetic recovery may use only its own new, exactly neutral
		// pure roll. Never throw it away, feed a negative roll or touch an
		// older necklace. The native item handler decides whether it is used.
		target, pet, why := journeyPet(e)
		if unblock && a.mmRecoverBlocked && pet == m && why == "" && necklaceChange(m, it) == (necklaceEffect{}) && m.HP > 0 && !m.Guard && !m.Away && m.CommissionID == 0 && m.MailItem == nil {
			w.itemUse(e, slot, target+1)
		}
		return
	}
	w.dropItem(e, slot)
	if e.inv[slot] == nil {
		w.recordAIProfile(e.aiActor, "灵石", fmt.Sprintf("专训试验清理本次镶嵌的混合项链 #%d（%s）", it.ID, necklaceChange(m, it)))
	}
}

// Prefer later colors first. When one growth stat reaches 50, leftover
// stones of that color cannot preempt the next (earlier) native exchange.
func (w *World) stoneCampaignTarget(e *entity, m *Pet) stoneHunt {
	facts := MarefiaStoneReferences()
	var next stoneHunt
	for _, f := range facts {
		h := mmHunts[f.Script]
		if m.Alloc[h.stat] >= 50 {
			continue
		}
		if w.hasItem(e, h.Item) || e.floor == h.Floor || e.floor == h.start {
			return h
		}
		next = h
	}
	// Only schedule a fresh trip at home. Stones to socket and trips in
	// progress take precedence above. A long fire-area hold need not
	// prevent gathering a different missing color on its own safe route.
	// For a bound pet or a care-only run, finish fire first. Water
	// reaching 50 with one raw left would mask fire at the grandmother.
	if !e.aiActor.mmCareOnly && e.aiActor.mmTarget == nil && next.Item == 19627 && e.floor == fishingVillage && w.game.Battle != nil &&
		!w.hasItem(e, 13067) && !w.hasItem(e, 13047) && w.mmHuntHeld(e, next) &&
		w.residentTripCommitment(e) == "" && !w.residentWorkResumePending(e) {
		for i := len(facts) - 1; i >= 0; i-- {
			h := mmHunts[facts[i].Script]
			if h.Item != next.Item && m.Alloc[h.stat] < 50 && !w.mmHuntHeld(e, h) {
				return h
			}
		}
	}
	return next
}

const mmRecallLabel = "满石专训 · 回渔村 · "

func (w *World) stoneCampaignRecall(e *entity, reason string) bool {
	home, why := w.checkReturnHome(e)
	if why != returnHomeAllowed || home.Floor != fishingVillage && home.Floor != fishingElderHouse || w.kelFlightBlocked(e) {
		return false
	}
	e.aiActor.goal = mmRecallLabel + reason
	return w.returnHome(e)
}

func (w *World) stoneCampaignField(e *entity, m *Pet, h stoneHunt) bool {
	if e.x != h.X || e.y != h.Y || !h.ready(w, e) || w.Rules.EncounterRate <= 0 || w.encounterBlocked(e) {
		return false
	}
	// Fill a batch per paid departure, tapering near the cap. Keep space
	// for the next real drop and the grandmother's reward.
	want := min(12, max(2, 2*(50-m.Alloc[h.stat])))
	if w.countItem(e, h.Item) >= want {
		return w.stoneCampaignRecall(e, "本批采集完成")
	}
	// Prioritize field rations when drops fill the bag. A hunter with a
	// healing spirit would otherwise carry meals home and stop early.
	if w.freeBagSlots(e) < 9 && w.belowEncounterHP(e, 95) &&
		w.recoverWithAssist(e, fieldRecovery{medicine: true, healHP: 95, petHP: 95}) {
		return true
	}
	// Up to three natural drops can arrive in one battle. Once there
	// is a stone to socket keep one more slot for the necklace at home.
	room := 3
	if w.hasItem(e, h.Item) {
		room++
	}
	if w.freeBagSlots(e) < room {
		if w.packMarefiaSupplies(e, 5) || w.mmSupplyRoom(e) || w.aiActors.mmDiscardSurplus && (w.discardResidentOverflow(e, true) || w.dropResidentFieldJunk(e)) {
			return true
		}
		if w.freeBagSlots(e) < room {
			return w.stoneCampaignRecall(e, "预留掉落位置不足")
		}
	}
	_, maxMP := w.maxHPMP(e)
	if w.belowEncounterHP(e, 85) || e.char.MP >= 0 && e.char.MP*4 < maxMP && trainingBottles(w, e) > 0 {
		care := basicResidentFieldRecovery()
		care.healHP, care.petHP = 85, 85
		return w.recoverWithAssist(e, care) ||
			w.refillFireEscort(e, care, maxMP) ||
			w.stoneCampaignRecall(e, "当前补给无法恢复")
	}
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if w.stonePetRest(e, area) {
		return w.stoneCampaignRecall(e, "护航宠休整")
	}
	if area == nil || area.ProbMax <= 0 || w.residentDownBlocked(e, area.Index) {
		return false
	}
	// A capture run spends turns attempting to capture an enemy.
	// For stationary combat use the same danger reports as a training
	// site. Recheck after every fight and keep the trainee out of battle.
	if !w.residentTrainingSpotSafe(e, area) {
		return w.stoneCampaignRecall(e, "猎场有风险")
	}
	if !w.now().Before(e.assist.nextEncounter) && !w.residentCaptureTripReady(e, aiWaypoint{x: e.x, y: e.y}) && !w.mmHuntEscortReady(e, m) {
		return w.stoneCampaignRecall(e, "护航战力或补给不足")
	}
	e.aiActor.goal = fmt.Sprintf("满石专训 · %s %d/%d", h.Name, w.countItem(e, h.Item), want)
	w.assistStationary(e, &e.assist.nextEncounter)
	return true
}

// A field cast needs its MP cost *above* the assist reserve. In the
// narrow gap just above the reserve the usual low-MP trigger is false.
// Buy no travel here. Use one ordinary bottle and recheck next tick.
func (w *World) refillFireEscort(e *entity, care fieldRecovery, maxMP int) bool {
	a := e.aiActor
	p := w.petAt(e, e.pets.Battle)
	if p == nil || a.mmTarget != p || a.mmBinding.resolve(e) != p || p.HP <= 0 || p.Away ||
		e.char.HP == 0 || e.char.MP < 0 || e.char.MP >= maxMP || e.busy() || e.window != nil {
		return false
	}
	if e.char.MP*100 < care.mp*maxMP {
		return false
	}
	hp := w.petMaxHP(p)
	forPet := p.HP*100 < hp*care.petHP
	missing := hp - p.HP
	if !forPet {
		// The same reserve gap affects the character after a heavy hit.
		top, _ := w.maxHPMP(e)
		if e.char.HP <= 0 || e.char.HP*100 >= top*care.healHP {
			return false
		}
		missing = top - e.char.HP
	}
	reserve := care.mp * maxMP / 100
	_, cost, spirit := w.healingSpiritChoice(e, missing, maxMP-reserve, false, forPet, false, "")
	if spirit == nil || cost <= e.char.MP-reserve {
		return false
	}
	slot := w.recoverySlotForChoice(e, false, false, maxMP-e.char.MP, "", true)
	if slot < 0 || residentReservesQuestItem(e, e.inv[slot].ID) {
		return false
	}
	before := e.char.MP
	w.useRecoveryField(e, e, slot, w.itemDef(e.inv[slot]), nil)
	return e.char.MP > before
}

func (w *World) mmHuntHeld(e *entity, h stoneHunt) bool {
	r, now := e.aiActor.resident, w.now()
	last := r.scriptExperience[h.Script]
	area := w.game.Battle.AreaAt(h.Floor, h.X, h.Y)
	// The stationary hunt dismounts on arrival. A fresh mounted
	// loadout in town must not clear the danger of fighting on foot.
	if e.pets != nil && e.pets.Ride >= 0 {
		onFoot, pets := *e, *e.pets
		pets.Ride, pets.RideInlaySprite = -1, 0
		onFoot.pets = &pets
		if !w.residentTrainingSpotSafe(&onFoot, area) {
			return true
		}
	}
	return now.Before(r.nextScriptTrial) || r.lastScript == h.Script && now.Before(r.lastScriptUntil) ||
		!last.Useful && now.Before(last.Until) || w.residentScriptOnHold(h.Script, h.start) ||
		w.stonePetRest(e, area) || !w.residentTrainingSpotSafe(e, area)
}

func (w *World) stoneCampaignDeparture(e *entity, h stoneHunt) bool {
	p := w.aiActors.scripts[h.Script]
	if p == nil || p.Floor != h.start || w.importedAssistRoutes[h.Script].script == nil || w.kelFlightBlocked(e) {
		return false
	}
	r := e.aiActor.resident
	if w.mmHuntHeld(e, h) {
		e.aiActor.goal = "满石专训 · 等待猎场路线冷却"
		return true
	}
	bid := residentBid{Goal: "script", Script: h.Script}
	if w.residentWorkBlocked(e, bid) {
		return false
	}
	if e.floor == h.start {
		if _, ok := w.residentScriptStart(e, p); !ok {
			return false
		}
		if w.mmNextHuntFare(e, h, p) {
			return true
		}
		if !w.runResidentScoredAction(e, bid) {
			return false
		}
		// The regular world clock can spend several seconds per walkpos.
		// Account for this long approach on the current campaign run only.
		// beginArrival still sets its own normal encounter window.
		if run := r.script; run != nil && run.script == p && run.arrival == nil {
			travel := min(45*time.Minute, time.Duration(len(p.Code))*10*time.Second)
			if until := run.entryAt.Add(travel); run.expires.Before(until) {
				run.expires = until
			}
		}
		return true
	}
	if e.floor != fishingVillage {
		return false
	}
	id := []int{13071, 13066, 13067, 13070}[h.Item-19625]
	arrival := []activities.Point{{69, 51}, {63, 48}, {20, 36}, {74, 104}}[h.Item-19625]
	if !w.aiWalkable(h.start, arrival[0], arrival[1]) {
		return false
	}
	slot := -1
	for _, group := range []int{0, 1} {
		ticket := id - group*20
		arg := fmt.Sprintf("%d %d %d %d", group, h.start, arrival[0], arrival[1])
		if i := w.exactMarefiaFeather(e, ticket, arg); i >= 0 && !residentReservesQuestItem(e, ticket) {
			slot = i
			break
		}
		if w.hasItem(e, ticket) || w.poolItemCount(e, activities.ContractItem{ID: ticket}) > 0 {
			return false
		}
	}
	at := *e
	at.floor, at.x, at.y = h.start, arrival[0], arrival[1]
	if slot >= 0 {
		at = afterPracticeFlight(e, slot, h.start, arrival[0], arrival[1])
	}
	if _, ok := w.residentScriptStart(&at, p); !ok || w.arrivalDeparture(&at, p) != "" {
		return false
	}
	if slot < 0 {
		o := w.playerFeatherOffer(e, h.start)
		if o.shop == nil || o.good.def.ID != id && o.good.def.ID != id-20 || o.good.price <= 0 || o.good.price > min(7500, w.residentDiscretionaryGold(e)) || w.freeBagSlots(e) < 3 {
			return false
		}
		e.aiActor.goal = "满石专训 · 购买" + h.Gate.Village + "羽毛"
		return w.stepSouthPurchase(e, o)
	}
	w.itemUse(e, slot, 0)
	if e.floor != h.start {
		return false
	}
	w.saveAIActor(e)
	return true
}

// A bow can be a real upgrade over the combined spear and shield, but
// the normal one-slot preview rejects it while the shield is equipped.
// Preview both changes together, keeping the old gear in the bag.
func (w *World) stoneCampaignBow(e *entity) bool {
	const arm, off = data.SlotArm, data.SlotShield
	if w.freeBagSlots(e) < 4 || w.finalMarefiaReady(e) {
		return false
	}
	shield := e.inv[off]
	at, bag := *e, *e.inv
	at.inv = &bag
	space := -1
	if shield != nil {
		if shield.QuestReward || shield.Merged || residentReservesQuestItem(e, shield.ID) {
			return false
		}
		for i := data.EquipSlots; i < len(bag); i++ {
			if bag[i] == nil {
				space = i
				break
			}
		}
		if space < 0 {
			return false
		}
		bag[off], bag[space] = nil, shield
	}
	for i := data.EquipSlots; i < len(bag); i++ {
		it := bag[i]
		if it == nil || it.QuestReward || it.Merged || it.ID != 24139 && it.ID != 24140 {
			continue
		}
		target, gain, _ := w.residentLootUpgrade(&at, it)
		if target != arm || gain < w.residentItemValue(shield)+5 {
			continue
		}
		bag[i], bag[arm] = bag[arm], it
		magic, cost := w.equipMagic(&at, arm)
		if !recoverySpirit(magic) || cost != 0 {
			return false
		}
		if shield != nil {
			e.inv[off], e.inv[space] = nil, shield
			w.equipChanged(e, shield, nil)
		}
		w.ItemMoveLocked(e, i)
		w.recordAIProfile(e.aiActor, "装备", "灵石狩猎改用已有的免气回复弓，保留原装备")
		w.saveAIActor(e)
		return true
	}
	return false
}

// A full-strength escort can still exhaust all MP in the first few
// encounters. Buy ordinary energy medicine only when a healing spirit
// can use it, retaining the fare and room for loot.
// A paid hunt needs space for three native drops, a ticket and a
// necklace. Keep a sixth slot free. Once stocked for two treatments,
// restore the usual ten-slot reserve rather than buying to capacity.
func mmHuntReserve(doses, bottles int, hasSpirit bool) int {
	if doses < 2 && (!hasSpirit || bottles == 0) {
		return 6
	}
	return 10
}

func (w *World) stoneCampaignSupply(e *entity) residentSupplyPurchase {
	reserve := mmHuntReserve(w.kelDoses(e), trainingBottles(w, e), w.residentHasHealingSpirit(e))
	if m := w.stoneCampaignPet(e); m != nil && w.fordVeteran(e, m) != nil && w.residentDiscretionaryGold(e) > 15000 && w.kelDoses(e) < 6 {
		o := w.campSupplyReserve(e, m, reserve)
		if o.shop != nil {
			o.count = min(6-w.kelDoses(e), o.count)
			if reserve < 10 {
				o.count = min(o.count, 2-w.kelDoses(e))
			}
			if o.count > 0 {
				return o
			}
		}
	}
	if !w.residentHasHealingSpirit(e) {
		return residentSupplyPurchase{}
	}
	budget := w.residentDiscretionaryGold(e) - 7500
	bottles := 2
	offerReserve := 10
	if m := w.stoneCampaignPet(e); m != nil && e.aiActor.mmTarget != nil && e.aiActor.mmBinding.resolve(e) == e.aiActor.mmTarget {
		if w.stoneCampaignTarget(e, m).Item == 19627 {
			bottles = 6
		}
		// A paid field healer converts one bottle into several heals.
		// Retain room for travel, three drops and the exchange.
		_, mp := w.maxHPMP(e)
		if _, cost, heal := w.residentHealingSpirit(e, 150, mp, false, true); heal != nil && cost > 0 {
			reserve, offerReserve = 6, 6
			h := w.stoneCampaignTarget(e, m)
			if h.Item >= 19627 && m.Alloc[h.stat] < 49 || h.Item == 19625 && m.Alloc[h.stat] < 44 {
				bottles = 14
			}
		}
	}
	need := min(bottles-trainingBottles(w, e), w.freeBagSlots(e)-reserve)
	if need <= 0 || budget <= 0 {
		return residentSupplyPurchase{}
	}
	o := w.energySupplyOffer(e, fishingClinic, budget, 80, offerReserve)
	if o.shop != nil {
		// For remote hunts, the next 2000 fare dominates the small premium
		// for a denser bottle. Leave the quoted fare and ordinary reserves.
		if bottles > 6 && o.good.def.ID == 1511 && !residentReservesQuestItem(e, 1512) {
			_, maxMP := w.maxHPMP(e)
			for _, good := range w.npcShopGoods(o.shop) {
				if good.def != nil && good.def.ID == 1512 && good.price > 0 && good.price <= 375 && good.fame <= 0 && budget/good.price >= need && maxMP >= 80 && isEnergyRecovery(good.def) && !good.def.DropAtLogout && argNum(good.def.Argument, "气", 0) == 60 && argNum(good.def.Argument, "体", 0) == 0 {
					o.good = good
					break
				}
			}
		}
		o.count = min(need, budget/o.good.price)
	}
	return o
}

func (w *World) stepMarefiaStoneCampaign(e *entity, m *Pet) bool {
	if m == nil || w.stoneCampaignPet(e) != m {
		return false
	}
	r := e.aiActor.resident
	if r.script != nil || r.sharedAssist != nil || r.returning || r.scriptCheckpoint != nil || r.defeats > 0 || w.residentTripCommitment(e) != "" {
		return false
	}
	// Safe feeding runs first. A remaining necklace blocks all colors.
	if e.floor == fishingVillage && holdsGrowthNecklace(e.inv) {
		e.aiActor.goal = "满石专训 · 保留成长项链，等待手动处理"
		return true
	}
	if w.mmFeedEscort(e) {
		return true
	}
	// A clinic visit can leave a newly received pet in the active slot.
	// Recheck ownership and loyalty, never substitute the MM recipient.
	if e.floor == fishingVillage && e.aiActor.mmTarget != nil && w.petAt(e, e.pets.Battle) != e.aiActor.mmTarget &&
		e.aiActor.mmBinding != nil && e.aiActor.mmBinding.resolve(e) == e.aiActor.mmTarget &&
		r.petChoiceRoom == nil && !w.residentPetSwapHolds(e) && !w.assistPetSwapHolds(e) {
		for i, veteran := range e.pets.Pets {
			if veteran == e.aiActor.mmTarget && veteran != m && veteran.Level == MaxLevel && w.residentBattlePetAvailable(e, i) && w.petLoyalty(e, veteran) >= residentSafeBattleLoyalty && veteran.HP*100 >= w.petMaxHP(veteran)*85 {
				e.pets.Battle = i
				r.practicePet, r.previousBattlePet = nil, nil
				w.petsChanged(e)
				return true
			}
		}
	}
	if w.petAt(e, e.pets.Battle) == m {
		if r.petChoiceRoom != nil || w.residentPetSwapHolds(e) || w.assistPetSwapHolds(e) {
			return false
		}
		escort := w.fordVeteran(e, m)
		e.pets.Battle = -1
		for i, p := range e.pets.Pets {
			if escort != nil && p == escort {
				e.pets.Battle = i
			}
		}
		r.practicePet, r.previousBattlePet = nil, nil
		w.petsChanged(e)
	}
	h := w.stoneCampaignTarget(e, m)
	if h.Item == 0 || w.shinzoContactAt(fishingVillage, shinzoGrandmaContact) == nil {
		return false
	}
	c := w.fishingResidentCircuit()
	_, mp := w.maxHPMP(e)
	needCare := w.belowEncounterHP(e, 85) || w.petsHurt(e) || e.char.MP >= 0 && e.char.MP*4 < 3*mp
	switch e.floor {
	case h.Floor:
		return w.stoneCampaignField(e, m, h)
	case h.start:
		return w.stoneCampaignDeparture(e, h)
	case fishingElderHouse:
		w.walkAIResident(e, c.leaveHome[r.doorOffset])
		return true
	case c.marketFloor:
		offer := w.residentMeatOffer(e, c.marketFloor, false)
		if offer.shop == nil {
			w.walkAIResident(e, c.leaveMarket[r.doorOffset])
			return true
		}
		if goal := residentCounter(offer.shop); !goal.reached(e.x, e.y) {
			w.walkAIResident(e, goal)
			return true
		}
		return w.sellResidentSupplyOffer(e, offer)
	case fishingClinic:
		if !needCare {
			if o := w.stoneCampaignSupply(e); o.shop != nil {
				e.aiActor.goal = "满石专训 · 补充气力药"
				return w.stepSouthPurchase(e, o)
			}
			w.walkAIResident(e, c.leaveClinic[r.doorOffset])
		} else if !c.nurse.reached(e.x, e.y) {
			w.walkAIResident(e, c.nurse)
		} else {
			n := w.careNurse(c)
			if n == nil || w.residentDiscretionaryGold(e) < healerCost(e, n, true, true) {
				return false
			}
			w.residentClinicAt(e, n, true, true)
		}
		return true
	case fishingVillage:
		if w.packMarefiaSupplies(e, 12) || w.mmSupplyRoom(e) || w.stoneCampaignBow(e) {
			return true
		}
		n := w.shinzoContactAt(fishingVillage, shinzoGrandmaContact)
		if w.hasItem(e, h.Item) || w.aiActors.mmRecoverBlocked && w.marefiaSocketStone(e, n) != 0 {
			stone := w.marefiaSocketStone(e, n)
			if stone == 0 || stone != h.Item && !w.mmBlockingStone(e, m, stone) || w.freeBagSlots(e) < 1 {
				return false
			}
			if chebyshev(e, n) <= 1 {
				return w.socketResidentMarefia(e)
			}
			e.aiActor.goal = "满石专训 · 找祖母镶嵌" + MarefiaStoneReferences()[stone-19625].Name
			w.walkAIResident(e, aiWaypoint{x: n.x, y: n.y, radius: 1})
			return true
		}
		if needCare || w.stoneCampaignSupply(e).shop != nil {
			w.walkAIResident(e, c.enterClinic[r.doorOffset])
			return true
		}
		if w.freeBagSlots(e) < 14 && w.residentMeatOffer(e, c.marketFloor, false).shop != nil {
			w.walkAIResident(e, c.enterMarket[r.doorOffset])
			return true
		}
		if w.stoneCampaignDeparture(e, h) {
			return true
		}
		if w.residentDiscretionaryGold(e) >= 15000 {
			e.aiActor.goal = "满石专训 · 等待护航宠、余位或可用路线"
			return true
		}
		return false
	case 31705, 31201, 30003:
		return w.stoneCampaignRecall(e, "切换猎场")
	}
	return false
}

// Only a fit veteran with field recovery may continue a normal hunt
// after the initial route. Never use MM herself as the escort.
func (w *World) mmHuntEscortReady(e *entity, m *Pet) bool {
	p := w.petAt(e, e.pets.Battle)
	_, cost, heal := w.residentHealingSpirit(e, 150, max(0, e.char.MP), false, false)
	return e.char.Level == MaxLevel && p != nil && p != m && p.Owner == e.char.ID && p.Level == MaxLevel && w.residentBattlePetAvailable(e, e.pets.Battle) && w.petLoyalty(e, p) >= residentSafeBattleLoyalty && !w.belowEncounterHP(e, 85) && (heal != nil && (cost == 0 || e.char.MP >= 2*cost) || w.kelDoses(e) >= 2)
}

func (w *World) mmHunterGuard(e *entity, ft *fight) bool {
	if w.aiActors == nil || !w.aiActors.petFirstCampaign || ft.room.practiceArea == nil || ft.room.npc != nil || ft.room.pvp || len(ft.room.members) != 1 || e.inv == nil {
		return false
	}
	arm := e.inv[data.SlotArm]
	if arm == nil || arm.ID != 24139 && arm.ID != 24140 {
		return false
	}
	m := w.stoneCampaignTrainee(e)
	if m == nil {
		return false
	}
	h := w.stoneCampaignTarget(e, m)
	if h.Floor != e.floor || h.X != e.x || h.Y != e.y {
		return false
	}
	if h.Item != 19627 {
		return true
	}
	return w.mmFirePair(e, ft)
}

// For a single dragon keep both attackers. Against a pair the bow
// covers both targets and the escort guards between recovery turns.
func (w *World) mmFirePair(e *entity, ft *fight) bool {
	a := e.aiActor
	if ft.b == nil || ft != e.fight || e.char.Level != MaxLevel || a.mmTarget == nil ||
		a.mmBinding.resolve(e) != a.mmTarget || w.petAt(e, ft.pet) != a.mmTarget ||
		!ft.b.F[ft.slot+5].Alive() || !ft.b.F[ft.slot].Alive() {
		return false
	}
	count := 0
	for _, foe := range ft.b.F {
		if foe != nil && foe.Enemy() {
			count++
		}
	}
	return count == 2 && w.mmFreeGroupSpirit(e, ft.b.F[ft.slot]) != nil
}

// Only buy the local single for a likely repeat trip. Carry at most one,
// keep the healing reserve, and prefer a held or stored ticket of either
// type. The actual next trip still rechecks its current native conditions.
func (w *World) mmNextHuntFare(e *entity, h stoneHunt, p *activities.Script) bool {
	m := w.stoneCampaignPet(e)
	if m == nil || e.floor != h.start || h.Item < 19625 || h.Item > 19628 || m.Alloc[h.stat] > 48 || w.freeBagSlots(e) < 5 || w.residentDiscretionaryGold(e) < 17000 || w.arrivalDeparture(e, p) != "" {
		return false
	}
	id := []int{13071, 13066, 13067, 13070}[h.Item-19625]
	for _, item := range []int{id, id - 20} {
		if w.hasItem(e, item) || w.poolItemCount(e, activities.ContractItem{ID: item}) > 0 || residentReservesQuestItem(e, item) {
			return false
		}
	}
	o := w.playerFeatherOffer(e, h.start)
	if o.shop == nil || o.good.def.ID != id || o.good.price != 2000 || chebyshev(e, o.shop) > 32 {
		return false
	}
	goal := residentCounter(o.shop)
	// Dana's local counter is 24 tiles from the flight exit. Check
	// both walks before leaving the script entry area.
	probe := *e
	probe.x, probe.y = o.shop.x, o.shop.y
	if _, ok := w.residentScriptStart(&probe, p); !ok {
		return false
	}
	if !goal.reached(e.x, e.y) && !w.residentPathReaches(e, goal, 40) {
		return false
	}
	e.aiActor.goal = "满石专训 · 备下一趟单人羽毛"
	o.count = 1
	return w.stepSouthPurchase(e, o)
}

// A fully equipped hunter can select small groups on a normal escape
// floor. This is not a capture trip. Continue to honor recent losses,
// territory warnings, recovery stock and the current native stone order.
func (w *World) mmHarvestReady(e *entity, t arrivalTarget) bool {
	if t.item < 19625 || t.item > 19628 || w.aiActors == nil || !w.aiActors.petFirstCampaign || w.game.Battle == nil || w.Rules.EncounterRate <= 0 || e.hasAngelEncounterProtection() || slices.Contains(w.Rules.NoEscapeFloors, t.floor) {
		return false
	}
	m := w.stoneCampaignPet(e)
	if m == nil || !w.mmHuntEscortReady(e, m) || !w.arrivalSpace(e, t) {
		return false
	}
	h := w.stoneCampaignTarget(e, m)
	if h.Item != t.item || t.floor != h.Floor || t.x != h.X || t.y != h.Y {
		return false
	}
	it := e.inv[data.SlotArm]
	a := w.game.Battle.AreaAt(t.floor, t.x, t.y)
	return it != nil && (it.ID == 24139 || it.ID == 24140) && a != nil && a.ProbMax > 0 && !w.stonePetRest(e, a) && w.residentTrainingSpotSafe(e, a)
}

// Feed the original escort before buying another hunting ticket. A newly
// acquired pet must never inherit that assignment. Use the native pet shop
// budget, buy just one serving at a time and leave the travel reserve intact.
func (w *World) mmFeedEscort(e *entity) bool {
	if w.stoneCampaignPet(e) == nil {
		return false
	}
	c := w.fishingResidentCircuit()
	if e.floor != fishingVillage && e.floor != c.petShopFloor {
		return false
	}
	a, r := e.aiActor, e.aiActor.resident
	p := a.mmTarget
	if p != nil && a.mmBinding != nil && a.mmBinding.resolve(e) == p && w.petLoyalty(e, p) < residentReliableBackupLoyalty {
		for i, pet := range e.pets.Pets {
			if p != pet || !w.residentBattlePetAvailable(e, i) {
				continue
			}
			haveFood, protected := w.mmEscortFood(e)
			if protected {
				return false
			}
			if haveFood {
				return w.feedResidentPet(e, p, residentReliableBackupLoyalty)
			}
			gold := w.residentDiscretionaryGold(e)
			if gold <= 15000 || w.freeBagSlots(e) < 3 {
				break
			}
			offer := w.petFoodOfferAt(e, c.petShopFloor, min(gold/6, gold-15000))
			if offer.shop == nil || offer.good.fame > 0 || residentPetFoodLoyalty(offer.good.def) <= 0 {
				// No cash stock. A single normal exchange (life, budget,
				// stock and cooldown rules included) can rescue the trip.
				if w.petLoyalty(e, p) < residentSafeBattleLoyalty && !r.spendPending && r.spendRoom == nil &&
					!w.now().Before(r.nextBehaviorSpend) && w.residentAtExchangeCounter(e) && r.petChoiceRoom == nil &&
					!w.assistPetSwapHolds(e) && !w.residentPetSwapHolds(e) {
					probe, bag := *e, *e.pets
					probe.pets = &bag
					bag.Battle = i
					budget, _ := w.residentSpendBudgetFor(&probe, w.residentSpendRisk(&probe))
					open, _ := w.residentSpendCandidatesFor(&probe, min(10, budget), true)
					for _, o := range open {
						if o.item == nil || o.item.ID != 1598 || o.price != 10 || residentPetFoodLoyalty(o.item) != 30 {
							continue
						}
						if i != e.pets.Battle {
							e.pets.Battle = i
							r.practicePet, r.previousBattlePet = nil, nil
							w.petsChanged(e)
							return true
						}
						r.nextBehaviorSpend = w.now().Add(residentSpendCheckGap)
						return w.exchangeResidentOffer(e, o, "护航宠无法出战", "规则", "补充原护航宠忠诚")
					}
				}
				break
			}
			e.aiActor.goal = "满石专训 · 补充护航宠忠诚"
			if e.floor == fishingVillage {
				w.walkAIResident(e, c.enterPetShop[r.doorOffset])
				return true
			}
			return w.stepSouthPurchase(e, offer)
		}
	}
	if e.floor == c.petShopFloor {
		w.walkAIResident(e, c.leavePetShop[r.doorOffset])
		return true
	}
	return false
}

// feedResidentPet scores the entire bag. Keep protected food out of
// that choice even when a second, ordinary portion is available.
func (w *World) mmEscortFood(e *entity) (available, protected bool) {
	for _, it := range e.inv[data.EquipSlots:] {
		if it == nil || residentPetFoodLoyalty(w.itemDef(it)) <= 0 {
			continue
		}
		if it.Merged || it.QuestReward || residentReservesQuestItem(e, it.ID) {
			return false, true
		}
		available = true
	}
	return available, false
}
