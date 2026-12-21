package world

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"sa/server/internal/data"
)

const petBlessingQuest = "king-pet-blessing"

var petBlessingGate = shinzoContact{31, 51, "守门人", "WarpMan", "file:genout/wpm_32021_31_51", "bae1f0baec8e3060945137663029ed49493b947fab1b45d9b0ead94e7f3c2292"}

func outsideKingRoom(e *entity) bool { return e.floor == spiritKingFloor && e.y > 51 }
func kingGateIncomplete(e *entity) bool {
	for _, id := range transNeedEvents {
		if !e.eventDone(id) {
			return true
		}
	}
	return false
}

var petBlessingKing = shinzoContact{31, 28, "精灵王", "Transmigration", "file:giiru/event/sikkoku/ten.arg", "93652e0748cc845082f6913d178b1a988d9b815fb530f124024feb18f35d1a80"}

// Keep these identities only on the live bid. A restored ledger entry, a
// different battle pet or an old model response cannot confirm an exchange.
type petBlessing struct {
	king                             *entity
	target, mm                       *Pet
	slot, materialSlot, trans        int
	targetTemplate, materialTemplate int
	name                             string
}

// This is advice about the currently deployed pet, not a selection on behalf
// of a player. The native offer performs the same checks again on confirmation.
func (w *World) petBlessingAdvice(e *entity) string {
	count := 0
	var m *Pet
	for _, p := range e.pets.Pets {
		if !petIsMarefia(p) {
			continue
		}
		if p.Level > 79 {
			return "有超过 79 级的 MM，先不要与精灵王对话，否则会被清除。"
		}
		count++
		m = p
	}
	if count != 1 {
		return "转宠时请只携带一只本人 79 级 MM。"
	}
	if m.Level != 79 {
		return "先将本人的 MM 培养到 79 级。"
	}
	if m.Owner != e.char.ID {
		return "先核对 79 级 MM 的主人。"
	}
	if !w.petTransCheck(e) {
		return "人物需达到 80 级并完成成人礼、新藏委托和祖母领宠。"
	}
	if m.Away || m.Guard || m.CommissionID != 0 || m.MailItem != nil || m.Fused != 0 {
		return "这只 MM 暂不能用于转宠，请先核对状态。"
	}
	slot := e.pets.Battle
	p := w.petAt(e, slot)
	if p == nil || p == m {
		return "没有可核对的主战宠。请选择一只符合条件的 80 级以上宠物。"
	}
	if p.Away || p.Guard || p.CommissionID != 0 || p.MailItem != nil {
		return "主战宠暂不可用，请先核对状态。"
	}
	if p.Fused > 0 {
		return "融合宠和宠物蛋不能转生。"
	}
	if slot == e.pets.Ride {
		return "转宠前先解除目标宠的骑乘。"
	}
	if p.Level < transMinLevel {
		return "主战宠还没到 80 级。"
	}
	if p.Trans >= 2 {
		return "主战宠已完成两次转生。"
	}
	if w.marefia(e, p.Trans) != m {
		return "主战宠已转过一次，二转只接受本人 79 级二代 MM。"
	}
	if w.game == nil || w.game.Battle == nil || w.game.Battle.Temps[p.TempNo] == nil {
		return "主战宠资料不完整，暂不转生。"
	}
	return ""
}

func (w *World) residentPetBlessing(e *entity) *petBlessing {
	if e.floor != spiritKingFloor {
		return nil
	}
	return w.residentBlessingCandidate(e, nil)
}

// Only the active ledger owns the resident's next action. A native
// dark-cave entry resume needs this very check to quote its fare and
// travel. Never extend that exception to the king's separate exchange.
func (w *World) blessingResumeConflict(e *entity) bool {
	l := e.aiActor.resident.workLedger
	if w.residentLedgerMode() != residentLedgerOn || l == nil || l.Resume == nil || l.fromPreviousLife(e) {
		return false
	}
	// Pair protection also runs during intent renewal. Check the registered
	// program here. Dispatch and payment separately validate the live intent.
	res := l.Resume
	return e.floor == spiritKingFloor || res.Bid.Goal != "quest" || res.Bid.Quest != "dark-cave-entry" ||
		res.Key != residentBidWorkKey(res.Bid) || !w.now().Before(res.Deadline) ||
		res.Bid.Script != "" && (res.Bid.Script != residentDarkCaveEntryScript.ID || w.staleFundedActivity(res, w.now()))
}

// A cave script may check its travellers while running. This check never
// authorizes an exchange. The king requires a fresh bid after the last fight.
func (w *World) residentBlessingCandidate(e *entity, run *residentScriptRun) *petBlessing {
	return w.checkBlessingPair(e, run, false)
}

// A gear preview can only plan removal. Actual bids and exchanges always
// require both pets to be bare.
func (w *World) checkBlessingPair(e *entity, run *residentScriptRun, previewRemoval bool) *petBlessing {
	if !isResident(e) || w.aiActors == nil || !w.aiActors.adaptiveTraining || e.pets == nil || e.inv == nil {
		return nil
	}
	a := e.aiActor
	r := a.resident
	if a.owner != nil || a.entity != e || a.sparring || a.retiring || a.suspended ||
		a.meeting != nil || a.commission.State == "accepted" ||
		e.busy() || e.window != nil || e.party != nil || e.bus != nil || e.char.HP == 0 || e.assistTask != nil ||
		r.script != run || r.sharedAssist != nil || r.returning || r.prepTrip != nil || r.afterSupply != nil ||
		w.blessingResumeConflict(e) || residentHasFreight(e) ||
		w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: petBlessingQuest}) {
		return nil
	}
	if w.now().Before(r.nextPetQuest) || w.petBlessingAdvice(e) != "" {
		return nil
	}
	slot := e.pets.Battle
	p := w.petAt(e, slot)
	m := w.marefia(e, p.Trans)
	// A campaign authorizes only its original battle pet. The current
	// strongest pet, a recycled slot and a stale pointer cannot replace it.
	if w.aiActors.petFirstCampaign && residentCampaignProfile(e) &&
		(a.mmTarget != p || a.mmBinding.resolve(e) != p || m.LimitLevel != 79 || w.needsCampaignStones(e, m)) {
		return nil
	}
	if p.Owner != e.char.ID || !w.residentBattlePetAvailable(e, slot) ||
		p.KatanCatch || p.LimitLevel > 0 || p.TempNo == transSixPet || slices.Contains(transGuardians[:], p.TempNo) ||
		m.HP <= 0 || m.incubating() {
		return nil
	}
	for i, pet := range e.pets.Pets {
		if pet != m && pet != p {
			continue
		}
		if e.pets.Ride == i || e.pets.Standby&(1<<i) != 0 ||
			strings.HasPrefix(pet.Name, "*") || strings.HasPrefix(pet.FreeName, "*") ||
			(!previewRemoval || pet != p) && slices.ContainsFunc(pet.Items, func(it *Item) bool { return it != nil }) {
			return nil
		}
	}
	// Never sacrifice existing necklaces. Only the experimental,
	// opted-in training pair may finish with a small residual drop.
	for _, item := range e.inv[data.EquipSlots:data.ItemSlots] {
		if item == nil {
			continue
		}
		for _, ids := range petTransDelItems {
			if item.ID >= ids[0] && item.ID <= ids[1] && (item.ID < 19625 || item.ID > 19628 || !w.mmBlessingRemainder(e, m)) {
				return nil
			}
		}
	}
	if (e.floor != spiritKingFloor || outsideKingRoom(e)) && (kingGateIncomplete(e) || w.shinzoContactAt(spiritKingFloor, petBlessingGate) == nil) {
		return nil
	}
	n := w.shinzoContactAt(spiritKingFloor, petBlessingKing)
	if n == nil {
		return nil
	}
	return battlePetBlessing(e, n, p, m)
}

func battlePetBlessing(e, n *entity, p, m *Pet) *petBlessing {
	return &petBlessing{king: n, target: p, mm: m, slot: e.pets.Battle, materialSlot: slices.Index(e.pets.Pets[:], m), trans: p.Trans, targetTemplate: p.TempNo, materialTemplate: m.TempNo, name: p.displayName()}
}

// Native windows own the actual exchange, including the final identity check,
// growth calculation, removal of MM, quest flag and persistence.
func (w *World) stepPetBlessing(e *entity, bid residentBid) bool {
	r := e.aiActor.resident
	b := bid.blessing
	if b == nil || !w.now().Before(r.intent.Until) || residentSelectedBid(r.intent).blessing != b {
		return false
	}
	if live := w.residentPetBlessing(e); live == nil || *live != *b {
		return false
	}
	n := b.king
	if outsideKingRoom(e) {
		n = w.shinzoContactAt(e.floor, petBlessingGate)
	}
	if chebyshev(e, n) > 1 {
		x, y := e.x, e.y
		w.walkAIResident(e, aiWaypoint{x: n.x, y: n.y, radius: 1})
		return x != e.x || y != e.y
	}
	if outsideKingRoom(e) {
		defer func() { e.window = nil }()
		return w.passRebirthGate(e, n)
	}
	if !w.selectPetBlessing(e, b) {
		return false
	}
	defer func() { e.window = nil }()
	w.npcWindowReply(e.id, n.id, e.window.seq, BtnYes, "")
	if e.pets.Pets[b.slot] != b.target || b.target.Trans != b.trans+1 || b.target.Level != 1 || !e.eventNow(71) || slices.Contains(e.pets.Pets[:], b.mm) {
		return false
	}
	r.intent.Until, r.nextIntent = w.now(), w.now()
	w.saveAIActor(e)
	return true
}

// Stop at the native confirmation. A player must answer this window in
// person. Only stepPetBlessing may confirm on behalf of a free resident.
func (w *World) selectPetBlessing(e *entity, b *petBlessing) (selected bool) {
	if b == nil || b.king == nil || e.floor != spiritKingFloor || e.busy() || e.window != nil ||
		w.shinzoContactAt(e.floor, petBlessingKing) != b.king || chebyshev(e, b.king) > 1 ||
		e.pets == nil || w.petBlessingAdvice(e) != "" || b.target != w.petAt(e, e.pets.Battle) ||
		b.mm != w.marefia(e, b.target.Trans) || *b != *battlePetBlessing(e, b.king, b.target, b.mm) {
		return false
	}
	n := b.king
	w.face(e, n)
	w.talkNPC(e, n)
	defer func() {
		if !selected {
			w.dismissWindow(e)
		}
	}()
	for _, step := range []int{seqPetTransStart, seqPetTransSelect, seqPetTransSelPet, seqPetTransMain1} {
		win := e.window
		if win == nil || win.npc != n.id || win.petTrans == nil || win.petTrans.step != step || win.petTrans.marefia != b.mm {
			return false
		}
		answer, input := BtnYes, ""
		switch step {
		case seqPetTransStart:
			answer = BtnNext
		case seqPetTransSelPet:
			if win.petTrans.pets[b.slot] != b.target {
				return false
			}
			answer, input = 0, strconv.Itoa(b.slot+1)
		case seqPetTransMain1:
			return win.petTrans.slot == b.slot && win.petTrans.name == b.name &&
				win.petTrans.pets[b.slot] == b.target && b.stillTravelling(e)
		}
		w.npcWindowReply(e.id, n.id, win.seq, answer, input)
	}
	return false
}

// A checkpoint can resume a walk, never a trade. Compare both persisted
// pet records and slots, including same-template pets with different stats.
// No names or raw pet records go into the checkpoint.
func (b *petBlessing) caveStamp() string {
	if b == nil {
		return ""
	}
	raw, err := json.Marshal([2]*Pet{b.target, b.mm})
	if err != nil {
		return "invalid"
	}
	return fmt.Sprintf("%d/%d/%x", b.slot, b.materialSlot, sha256.Sum256(raw))
}

func (run *residentScriptRun) bindCavePets(pair *petBlessing) {
	run.cavePets = pair
	run.battleChosen, run.mountChosen = true, true
}

func (b *petBlessing) stillTravelling(e *entity) bool {
	return e.pets != nil && e.pets.Battle == b.slot && e.pets.Pets[b.slot] == b.target &&
		e.pets.Pets[b.materialSlot] == b.mm && b.target.TempNo == b.targetTemplate && b.mm.TempNo == b.materialTemplate &&
		b.target.Trans == b.trans && b.target.displayName() == b.name
}

// The optional leveling campaign normally hunts character guardians first.
// Leave an eligible pet trip on the shared cave maps to normal scoring.
func (w *World) residentOnPetCaveTrip(e *entity) bool {
	r := e.aiActor.resident
	if r.script != nil {
		return r.script.cavePets != nil
	}
	if cp := r.scriptCheckpoint; cp != nil && cp.Resident != nil && cp.Resident.CavePair != "" {
		return true
	}
	if e.pets == nil || !hasMatureMarefia(e) || w.residentBlessingCandidate(e, nil) == nil {
		return false
	}
	if e.floor >= 32001 && e.floor <= spiritKingFloor || e.floor == 300 && w.canReachPetCaveEntrance(e) {
		return true
	}
	step, ok := w.petCaveTravel(e)
	// Missing fare belongs to this trip. A guardian hunt must not
	// buy the same ticket without the quest budget and slot checks.
	return ok && (step.Blocked == "" || step.Lack != nil && step.Lack.Name == fordeFeather)
}

func (w *World) canReachPetCaveEntrance(e *entity) bool {
	plan, ok := playerAssistPlan(playerQuestPrefix + "dark-cave-entry")
	if !ok {
		return false
	}
	step, ok := w.nativeActivityStepWithSubplan(e, plan, true)
	return ok && step.Blocked == ""
}

// Protect a paused pair before its checkpoint is validated and the short
// gaps outside the interpreter (shopping and the walk to the king).
// Never restore a pet or authorize an exchange from an old instruction.
func (w *World) pendingCavePair(e *entity) bool {
	r := e.aiActor.resident
	if r.script != nil {
		return false
	}
	if cp := r.scriptCheckpoint; cp != nil && cp.Resident != nil && cp.Resident.CavePair != "" && residentRebirthCavePlan(cp.Resident.ActivityID) {
		return true
	}
	if e.pets == nil || !hasMatureMarefia(e) {
		return false
	}
	if e.floor == spiritKingFloor {
		return w.residentPetBlessing(e) != nil
	}
	// Allow one scheduling interval for renewal while walking to the shop.
	return w.now().Before(r.intent.Until.Add(residentStepGap)) && residentSelectedBid(r.intent).Quest == "dark-cave-entry" && w.residentBlessingCandidate(e, nil) != nil
}

// resumeMMBlessing returns the original veteran to battle after training.
// Leave travel, fares, cave fights and the king's bid to their native steps.
func (w *World) resumeMMBlessing(e *entity) bool {
	if w.aiActors == nil || !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) ||
		e.pets == nil || e.inv == nil || e.char.Trans != 0 || e.eventNow(71) ||
		!hasMatureMarefia(e) || kingGateIncomplete(e) || !w.petTransCheck(e) {
		return false
	}
	a := e.aiActor
	r := a.resident
	if a.owner != nil || a.sparring || a.retiring || a.suspended || a.entity != e || a.commission.State == "accepted" ||
		e.party != nil || e.busy() || e.window != nil || e.bus != nil || e.follow != nil || e.char.HP == 0 || e.char.HP < -1 ||
		r.script != nil || r.scriptCheckpoint != nil || r.sharedAssist != nil || e.assistTask != nil ||
		r.returning || r.prepTrip != nil || r.afterSupply != nil || r.pendingSupply != nil ||
		r.petChoiceRoom != nil || w.residentTripCommitment(e) != "" || w.blessingResumeConflict(e) {
		return false
	}
	_, m, reason := journeyPet(e)
	if reason != "" || m == nil || m.Level != 79 || m.LimitLevel != 79 || w.needsCampaignStones(e, m) {
		return false
	}
	if a.mmTarget == nil || a.mmBinding.resolve(e) != a.mmTarget {
		if a.goal != mmBindingPaused {
			a.goal = mmBindingPaused
			w.saveAIActor(e)
		}
		return true
	}
	slot := slices.Index(e.pets.Pets[:], a.mmTarget)
	if slot < 0 || !w.residentBattlePetAvailable(e, slot) || a.mmTarget.Owner != e.char.ID ||
		w.petBlessingAdvice(residentWithBattlePet(e, slot)) != "" {
		return false
	}
	if e.pets.Battle != slot {
		if w.residentPetSwapHolds(e) || w.assistPetSwapHolds(e) || w.petLoyalty(e, a.mmTarget) < residentSafeBattleLoyalty {
			return false
		}
		e.pets.Battle = slot
		r.practicePet, r.previousBattlePet = nil, nil
		w.petsChanged(e)
		return true
	}
	// The free walk and the native approach share Forde. Recheck the
	// original pair on arrival, before ordinary training takes the exit.
	if e.floor == 5000 && w.resumeMMCaveOnFoot(e) {
		return true
	}
	// The quote requires a reliable escort, even after the clinic fully
	// restores HP. Use the ordinary pet shop and food, not a weaker
	// travel threshold or a replacement for the bound pet.
	if e.floor == fishingVillage && !a.mmCareOnly && r.defeats == 0 &&
		!w.residentReturnNeedsClinic(e) && w.deferTrainingForMM(e) &&
		w.petLoyalty(e, a.mmTarget) < residentReliableBackupLoyalty {
		if have, protected := w.mmEscortFood(e); !protected {
			if have && w.feedResidentPet(e, a.mmTarget, residentReliableBackupLoyalty) {
				return true
			}
			if pet, _ := w.residentPetNeedingFood(e); !have && pet == a.mmTarget && w.stepResidentPetCare(e) {
				return true
			}
		}
	}
	// Do not lose a paid cave run to an unrelated expedition during
	// the existing defeat cooldown. Remain available for treatment.
	// At expiry the regular planner must quote and qualify a new run.
	if e.floor == fishingVillage && !a.mmCareOnly && r.defeats == 0 && !residentHasFreight(e) &&
		w.petCaveRetryHeld(e, "dark-cave-entry") && !w.residentReturnNeedsClinic(e) {
		a.goal = "MM 专训 · 漆黑战败冷却，保留原战宠与 MM，暂不购票"
		return true
	}
	if mmFinalPracticeFloor(e) {
		if home, why := w.checkReturnHome(e); why == returnHomeAllowed &&
			(home.Floor == fishingVillage || home.Floor == fishingElderHouse) {
			return w.returnHome(e)
		}
	}
	if e.floor == fishingElderHouse {
		w.walkAIResident(e, r.circuit.leaveHome[r.doorOffset])
		return true
	}
	return false
}

// EnableMMBlessingResidue allows only the two designated trainees to
// finish with at most one non-storable raw stone of each kind. It neither
// discards items nor persists authorization when the world is restarted.
func (w *World) EnableMMBlessingResidue() {
	if a := w.aiActors; a != nil && a.fixedLevelingCampaign && a.petFirstCampaign {
		a.mmUseResidualStones = true
	}
}

// EnableMMTrialBatch only takes effect in a trial build. Enabling the
// singular permission is a separate prerequisite in the same world.
func (w *World) EnableMMTrialBatch() {
	if a := w.aiActors; mmTrialBuild && a != nil && a.mmUseResidualStones && a.fixedLevelingCampaign && a.petFirstCampaign {
		a.mmReplayBatch = true
	}
}

// A successful native blessing consumes every remaining growth item.
// With explicit consent, one per element or one batch in a trial world.
// Never touch a necklace, a listed stone or a storable item.
func (w *World) mmBlessingRemainder(e *entity, m *Pet) bool {
	a := w.aiActors
	if a == nil || !a.fixedLevelingCampaign || !a.petFirstCampaign || !a.mmUseResidualStones ||
		!residentCampaignProfile(e) || e.aiActor.mmCareOnly || e.aiActor.owner != nil || e.char.Trans != 0 || e.char.Level != MaxLevel || e.eventNow(71) || e.eventDone(71) ||
		m == nil || m.TempNo != transPetRebel || m.Level != 79 || m.LimitLevel != 79 || m.Alloc != [4]int{50, 50, 50, 50} || m.Owner != e.char.ID ||
		e.aiActor.mmTarget == nil || e.aiActor.mmBinding.resolve(e) != e.aiActor.mmTarget || w.petAt(e, e.pets.Battle) != e.aiActor.mmTarget || holdsGrowthNecklace(e.inv) {
		return false
	}
	var found [4]bool
	remaining := 12 // no more than one hunt batch, even in isolated replays
	for _, it := range e.inv[data.EquipSlots:] {
		if it == nil || it.ID < 19625 || it.ID > 19628 {
			continue
		}
		def := w.itemDef(it)
		if _, listed := e.aiActor.resident.listedSince[it]; listed {
			return false
		}
		if remaining == 0 || (found[it.ID-19625] && !a.mmReplayBatch) || it.Pile < 0 || it.count() != 1 || *it != (Item{ID: it.ID, Pile: it.Pile}) ||
			def == nil || poolable(def) || residentReservesQuestItem(e, it.ID) {
			return false
		}
		remaining--
		found[it.ID-19625] = true
	}
	return found != [4]bool{}
}

// Only withhold a new, unrelated island bid. A ticket, a pending
// handoff or an accepted trip is never cancelled to make room for MM.
func (w *World) deferIslandForMM(e *entity, id string) bool {
	switch id {
	case heroFireStonePlan, heroWaterStonePlan, "hero-shell", "hero-island-entry":
		m := w.mmBetweenTrips(e)
		if m == nil || e.aiActor.mmPracticeOnly || w.residentWorkResumePending(e) ||
			residentSelectedBid(e.aiActor.resident.intent).Quest == id {
			return false
		}
		// A funded trainee with an unlocked next level already has a
		// destination. Do not open an unrelated island expedition.
		if m.Level < 75 {
			switch e.floor {
			case fishingVillage, fishingElderHouse, fishingClinic, 2001, 2009, 1000, 1005:
				return m.Level < m.LimitLevel && w.residentDiscretionaryGold(e) > 19000
			}
			return false
		}
		return e.floor == fishingVillage && !e.aiActor.resident.returning && m.LimitLevel == 79 && !w.needsCampaignStones(e, m) && !(m.Level == 79 && e.aiActor.mmCareOnly)
	default:
		return false
	}
}

// The last training leg and the cave share the same departure village.
// Never cancel a paid trip, a signed contract, or a player's control.
func (w *World) mmBetweenTrips(e *entity) *Pet {
	if w.aiActors == nil || !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) ||
		e.char.Level != MaxLevel || e.char.Trans != 0 || e.eventNow(71) || e.eventDone(71) ||
		e.party != nil || e.pets == nil || e.inv == nil || e.assistTask != nil || e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" {
		return nil
	}
	a, r := e.aiActor, e.aiActor.resident
	if !a.mmCareOnly && (a.mmTarget == nil || a.mmBinding.resolve(e) != a.mmTarget) {
		return nil
	}
	_, m, why := journeyPet(e)
	if why != "" || m == nil || m.TempNo != transPetRebel || m.Owner != e.char.ID || m.Away {
		return nil
	}
	if r.intent.heroDeparture != nil || r.intent.heroGate || r.intent.heroReload != nil || r.intent.heroFallback != nil || r.intent.heroFeather != nil || w.now().Before(r.nativeRouteFees[heroEntryFareKey]) ||
		r.script != nil || r.scriptCheckpoint != nil || r.sharedAssist != nil || r.prepTrip != nil || r.stockTrip != nil || residentHasFreight(e) || w.residentTripCommitment(e) != "" || w.blessingResumeConflict(e) {
		return nil
	}
	return m
}

// Remain on the Kalutana to Jaja supply corridor after a field drop.
func kelStockLeg(e *entity, m *Pet) bool {
	return (e.floor == 4000 || e.floor == 200 || e.floor == 3000) && m != nil && m.Level == 30 && m.LimitLevel == 35 && m.EnemyID == 1479
}

// Do not spend a new training fare on a max-level character when the
// designated pair is already funded. A poor resident can still earn fares.
func (w *World) deferTrainingForMM(e *entity) bool {
	if e.floor != fishingVillage && e.floor != 4000 && e.floor != 200 && e.floor != 3000 {
		return false
	}
	m := w.mmBetweenTrips(e)
	if m == nil || e.aiActor.mmPracticeOnly || w.residentWorkResumePending(e) {
		return false
	}
	switch {
	case kelStockLeg(e, m):
		if !w.aiActors.adaptiveTraining || w.hasItem(e, 13061) && w.kelMissingReturns(e, m) == 0 || !e.eventDone(70) || !w.hasItem(e, 19624) {
			return false
		}
	case e.floor != fishingVillage:
		return false
	case (m.LimitLevel == 60 || m.LimitLevel == 70) && fordStage(e, m):
		if !w.aiActors.adaptiveTraining || !e.eventDone(70) || !w.hasItem(e, 19624) {
			return false
		}
	default:
		if m.Level < 75 || m.LimitLevel != 79 || m.Alloc != [4]int{50, 50, 50, 50} || m.Level == 79 && e.aiActor.mmCareOnly {
			return false
		}
	}
	r := e.aiActor.resident
	return !r.returning && r.nativeRouteID == "" && r.trainingRoute == nil && r.supportRoute == "" &&
		r.afterSupply == nil && r.pendingSupply == nil && e.assistOffer == nil &&
		!e.busy() && e.window == nil && e.bus == nil && e.follow == nil &&
		w.residentDiscretionaryGold(e) > 19000
}

// Reserve the next fresh departure for the original pair after the clinic.
// The regular quote and dispatch still own the budget and death cooldown.
func (w *World) mmCavePriority(e *entity) bool {
	return w.aiActors != nil && w.aiActors.petFirstCampaign && residentCampaignProfile(e) &&
		e.pets != nil && e.inv != nil && e.floor == fishingVillage && !e.aiActor.mmCareOnly && e.aiActor.mmTarget != nil &&
		e.char.Trans == 0 && !e.eventNow(71) && !e.eventDone(71) &&
		!w.petCaveRetryHeld(e, "dark-cave-entry") && w.residentOnPetCaveTrip(e)
}

// Never buy a ticket through this handoff. A rejected quote may have
// left the pair on the public overland route. The arrival grants neither
// a new payment nor authorization for the king's exchange.
func (w *World) resumeMMCaveOnFoot(e *entity) bool {
	const id = "dark-cave-entry"
	a, r := e.aiActor, e.aiActor.resident
	if e.floor != 5000 || a.mmCareOnly || a.mmPracticeOnly || e.char.Level != MaxLevel ||
		r.nativeRouteID != "giiru-forde-training" || r.supportRoute != "" || r.trainingRoute != nil ||
		r.stockTrip != nil || r.defeats != 0 || e.assistOffer != nil ||
		w.petCaveRetryHeld(e, id) || w.residentWorkResumePending(e) || w.aiActors.activeScriptTrials >= 6 ||
		a.mmTarget == nil || w.petLoyalty(e, a.mmTarget) < residentSafeBattleLoyalty || w.residentBlessingCandidate(e, nil) == nil {
		return false
	}
	program := w.aiActors.activityScripts[id]
	if program == nil || program.ID != residentDarkCaveEntryScript.ID ||
		w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: id, Script: program.ID}) ||
		w.residentWorkBlocked(e, residentBid{Goal: "script", Script: program.ID}) {
		return false
	}
	if prior := r.scriptExperience[program.ID]; !prior.Useful && w.now().Before(prior.Until) {
		return false
	}
	hp, _ := w.maxHPMP(e)
	plan, ok := playerAssistPlan(playerQuestPrefix + id)
	if !ok || decisionHP(e.char.HP, hp) < 80 || a.mmTarget.HP*4 < w.petMaxHP(a.mmTarget)*3 {
		return false
	}
	step, ok := w.residentActivityStep(e, plan)
	if !ok || step.Blocked != "" || step.Target.Action != "walk" || step.Target.To != 300 {
		return false
	}
	// A refused handoff must not post a new earning goal or failure.
	if prep, gap := w.residentActivityStartCheck(e, plan, step); gap != nil || len(prep) != 0 ||
		!w.tryResidentActivityScript(e, program, id, false) {
		return false
	}
	r.nativeRouteID, r.nativeRouteStep = "", 0
	r.fordeShortcutLoadout = nil
	return true
}
