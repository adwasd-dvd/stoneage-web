package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

// fillResidentBag fills every free bag slot with copies of a cheap shop item
// the resident keeps (not junk), then turns the first junkSlots of them into
// junk the village shop buys. It returns how many junk slots it made.
func fillResidentBag(t *testing.T, w *World, e *entity, junkSlots int) int {
	t.Helper()
	var keep, junk *data.ItemDef
	for _, def := range w.game.Items {
		if def == nil {
			continue
		}
		probe := &Item{ID: def.ID}
		e.inv[data.ItemSlots-1] = probe
		isJunk := w.residentJunk(e, data.ItemSlots-1) != nil
		sellable := isJunk && junk == nil && def.Cost > 0 && w.residentHasHomeJunkSale(e)
		e.inv[data.ItemSlots-1] = nil
		switch {
		case keep == nil && !isJunk && residentMeat(def):
			keep = def
		case sellable:
			junk = def
		}
		if keep != nil && junk != nil {
			break
		}
	}
	if keep == nil || junk == nil {
		t.Skip("the test data has no keepable meat or sellable junk")
	}
	made := 0
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		if e.inv[slot] != nil {
			continue
		}
		def := keep
		if made < junkSlots {
			def, made = junk, made+1
		}
		e.inv[slot] = w.newItem(def)
	}
	return made
}

// Codex review of #673: a route refused for bag space sends the resident to
// sell junk only when the sale opens that route. When selling cannot free
// enough slots, the village recheck goes on to the lower tier instead of
// sending the resident round the resupply loop again.
func TestResidentGateSkipsJunkTripThatCannotOpenTheRoute(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		e.char.Level, e.char.Charm, e.char.Gold = 55, 100, 50000
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 53, 10000
		pet.HP = w.petMaxHP(pet)
		// Close the walking dungeons, so the native routes decide.
		loadout := w.residentTrainingLoadout(e)
		fresh := residentTrainingSample{UnsafeLoadout: &loadout, UnsafeUntil: now.Add(-time.Minute), UnsafeLevel: 55, UnsafeParty: 1}
		r.training.known = map[int]residentTrainingSample{}
		for _, d := range residentDungeons {
			r.training.known[-d.floor] = fresh
		}
		// One junk slot: selling it frees 1 slot, fewer than any route needs
		// with a full bag (the shipped routes ask for 1-3; a full bag stays 1
		// short of 2).
		fillResidentBag(t, w, e, 1)
		if w.freeBagSlots(e) != 0 || !w.residentHasHomeJunkSale(e) {
			t.Skipf("scenario: free %d, junk sale %v", w.freeBagSlots(e), w.residentHasHomeJunkSale(e))
		}
		// Every route needs at least 2 slots here, so one sold slot opens none.
		for i := range residentTrainingDestinations {
			if script := residentTrainingDestinations[i].script; script != nil && script.MinFreeBag < 2 {
				previous := script.MinFreeBag
				script.MinFreeBag = 2
				t.Cleanup(func() { script.MinFreeBag = previous })
			}
		}
		for range 4 {
			w.stepResidentGateLayover(e)
			if r.returning {
				t.Fatal("a junk sale that cannot open the route must not send the resident round the resupply loop")
			}
			*now = now.Add(time.Minute)
		}
		if !w.residentLowYieldTrainingAllowed(e) {
			t.Error("the recheck should go on to the lower tier")
		}
		for _, h := range e.aiActor.history {
			if h.Text == "练级路线需要背包空位，先回商店卖掉杂物" {
				t.Error("no junk trip should be recorded")
			}
		}

		// The helper itself: with the sea open again, selling two junk slots
		// opens a two-slot route, while selling one does not.
		delete(r.training.known, -residentDungeons[2].floor)
		clearBag := func() {
			for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
				e.inv[slot] = nil
			}
		}
		clearBag()
		fillResidentBag(t, w, e, 2)
		probe := w.residentDecisionProbe(e)
		if _, ready := w.inspectResidentNativeTraining(probe, nil); ready {
			t.Fatal("scenario: a full bag should refuse every route")
		}
		if !w.residentJunkSaleOpensRoute(probe) {
			t.Skip("no native route opens for this resident in the test data once the bag is cleared")
		}
		// Codex re-review: near the gold cap only one of the two piles sells
		// (residentJunkOffer keeps each sale under the cap), so the bag stays
		// one slot short and the route does not open.
		var pile *Item
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			if w.residentJunk(e, slot) != nil {
				pile = e.inv[slot]
				break
			}
		}
		total := w.residentHomeJunkPrice(e, w.itemDef(pile)) * pile.count()
		if total <= 0 {
			t.Fatal("scenario: the junk pile must have a home buyer")
		}
		gold := e.char.Gold
		e.char.Gold = maxGold(e.char.Trans) - 1 - total - total/2
		if w.residentJunkSaleOpensRoute(w.residentDecisionProbe(e)) {
			t.Error("near the gold cap only one pile sells; the route must not count as opening")
		}
		if offer, _ := w.residentHomeJunkOffer(e); offer.shop == nil {
			t.Error("scenario: one pile should still sell under the cap")
		}
		e.char.Gold = gold
		if !w.residentJunkSaleOpensRoute(w.residentDecisionProbe(e)) {
			t.Error("with room under the cap both piles sell and the route opens")
		}
		clearBag()
		fillResidentBag(t, w, e, 1)
		if w.residentJunkSaleOpensRoute(w.residentDecisionProbe(e)) {
			t.Error("selling one slot cannot open a two-slot route")
		}
		// One sale leaves the route one slot short. Only ordinary town
		// junk can supply the second slot, never a path blocker (#669).
		cheap, _ := residentTestJunk(t, w, e)
		const second = data.EquipSlots + 1
		def := w.game.Items[2844]
		if def == nil || !def.BlocksWalk || def.VanishDrop {
			t.Error("expected persistent blocking item 2844")
			return
		}
		blocker := w.newItem(def)
		e.inv[second] = blocker
		if w.residentJunkSaleOpensRoute(w.residentDecisionProbe(e)) || e.inv[second] != blocker {
			t.Error("town forecast counted or removed blocking item 2844")
		}
		e.inv[second] = w.newItem(cheap)
		if !w.residentJunkSaleOpensRoute(w.residentDecisionProbe(e)) {
			t.Error("one sale and one ordinary town drop should open the route")
		}
		if w.freeBagSlots(e) != 0 {
			t.Error("the check must not change the resident's own bag")
		}
	})
}

func TestResidentGateForageMarket(t *testing.T) {
	for _, scenario := range []string{"hunt", "junk", "mixed", "gap closed", "partial pile", "shadow", "lost exit", "timeout"} {
		t.Run(scenario, func(t *testing.T) { testGateForageMarket(t, scenario) })
	}
}
func testGateForageMarket(t *testing.T, scenario string) {
	w, _, game := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		e.char.Level, e.char.Gold, e.char.HP = 102, 1000, -1
		e.setEventDone(4) // Already preparing for rebirth.
		w.aiActors.workLedger = residentLedgerOn
		w.Rules.DropRate = 1
		e.inv = &inventory{}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(game.Items[1612])
			e.inv[i].QuestReward = i >= data.EquipSlots+6
		}
		r.workLedger = &residentWorkLedger{Life: e.char.ID}
		if _, ok := w.gateForageMarket(e); ok {
			t.Fatal("no gold block")
		}
		r.workLedger.Blocked = []residentWorkBlock{{Key: "script:gate", Reason: residentBlockGold, NeedGold: 8102, RetryAfter: now.Add(time.Hour)}}
		e.inv[data.EquipSlots+5].QuestReward = true
		if _, ok := w.gateForageMarket(e); ok {
			t.Fatal("selling a single spare cannot enable hunting")
		}
		e.inv[data.EquipSlots+5].QuestReward = false
		e.inv[data.EquipSlots+6].QuestReward = false
		e.inv[data.EquipSlots+7].QuestReward = false
		before := e.inv.String()
		w.aiActors.workLedger = residentLedgerShadow
		if _, ok := w.gateForageMarket(e); ok {
			t.Fatal("shadow ledger changed actions")
		}
		w.aiActors.workLedger = residentLedgerOn
		c := *r.circuit
		r.circuit = &c
		c.leaveMarket[r.doorOffset] = aiWaypoint{}
		if _, ok := w.gateForageMarket(e); ok {
			t.Fatal("missing market exit")
		}
		c.leaveMarket = fishingCircuit.leaveMarket
		c.leaveVillage[r.doorOffset] = aiWaypoint{}
		if _, ok := w.gateForageMarket(e); ok {
			t.Fatal("missing hunting exit")
		}
		c.leaveVillage = fishingCircuit.leaveVillage
		buyer := w.residentMeatOffer(e, c.marketFloor, false).shop
		x := buyer.x
		buyer.x = -100
		if _, ok := w.gateForageMarket(e); ok {
			t.Fatal("unreachable buyer")
		}
		buyer.x = x
		if scenario == "junk" || scenario == "mixed" {
			// Keep the original four rations and no more than one surplus.
			for i := data.EquipSlots + 4; i < data.EquipSlots+8; i++ {
				e.inv[i].QuestReward = true
			}
			if scenario == "mixed" {
				e.inv[data.EquipSlots+4].QuestReward = false
			}
			slot := data.EquipSlots + 5
			for _, def := range game.Items {
				if def == nil || def.Cost <= 0 || def.Cost > 1000 {
					continue
				}
				e.inv[slot] = w.newItem(def)
				if w.residentJunk(e, slot) != nil && w.residentJunkOffer(e, c.marketFloor, false).shop != nil {
					break
				}
			}
			if w.residentJunkOffer(e, c.marketFloor, false).shop == nil {
				t.Fatal("missing market junk")
			}
			if _, ok := w.gateForageMarket(e); ok != (scenario == "mixed") {
				t.Fatal("wrong eligibility with one junk stack")
			}
			e.inv[slot+1] = w.newItem(game.Items[e.inv[slot].ID])
			e.inv[slot+2] = w.newItem(game.Items[e.inv[slot].ID])
			before = e.inv.String()
		}
		if _, ok := w.gateForageMarket(e); !ok || e.inv.String() != before || e.char.Gold != 1000 {
			t.Fatalf("no safe market plan, available=%v", ok)
		}
		for range 120 {
			e.stepTokens = StepBurst
			*now = now.Add(time.Second)
			if e.floor == r.circuit.marketFloor {
				break
			}
			if !w.stepResidentGateLayover(e) {
				t.Fatal("lost market trip")
			}
		}
		if e.floor != r.circuit.marketFloor || r.training.gateLayover {
			t.Fatalf("missed shop floor=%d", e.floor)
		}
		if scenario != "hunt" && scenario != "mixed" && scenario != "junk" {
			switch scenario {
			case "timeout":
				*now = now.Add(4 * time.Minute)
			case "gap closed":
				r.workLedger.Blocked[0].NeedGold = 1001
			case "partial pile":
				for j := data.EquipSlots + 1; j < data.EquipSlots+8; j++ {
					e.inv[j].QuestReward = true
				}
				e.inv[data.EquipSlots].Pile = 8
			case "shadow":
				w.aiActors.workLedger = residentLedgerShadow
			case "lost exit":
				c.leaveVillage[r.doorOffset] = aiWaypoint{}
			}
			for range 100 {
				*now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.stepAIResident(e)
				if e.floor == c.marketFloor && r.gateForageUntil.IsZero() {
					t.Fatal("released shop guard before exit")
				}
				if e.floor != c.marketFloor {
					break
				}
			}
			want := 0
			if scenario == "gap closed" {
				want = 1
			}
			if e.floor != fishingVillage || w.freeBagSlots(e) != want || (want == 0 && e.char.Gold != 1000) {
				t.Fatalf("failed to stop sale floor=%d slots=%d gold=%d", e.floor, w.freeBagSlots(e), e.char.Gold)
			}
			return
		}
		for range 120 {
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			if w.freeBagSlots(e) >= 2 {
				break
			}
			w.stepAIResident(e)
			if r.gateForageUntil.IsZero() {
				t.Fatalf("lost plan floor=%d goal=%s returning=%v busy=%v route=%s slots=%d defeats=%d hp=%d", e.floor, e.aiActor.goal, r.returning, e.busy(), r.nativeRouteID, w.freeBagSlots(e), r.defeats, e.char.HP)
			}
		}
		remaining, _ := w.gateForageOffer(e, e.floor, false)
		if w.freeBagSlots(e) != 2 || e.char.Gold <= 1000 || remaining.shop == nil {
			t.Fatalf("expected two sales only free=%d gold=%d", w.freeBagSlots(e), e.char.Gold)
		}
		for range 120 {
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			if e.floor == fishingOutskirts {
				break
			}
			w.stepAIResident(e)
			if r.gateForageUntil.IsZero() {
				t.Fatalf("lost plan floor=%d goal=%s returning=%v busy=%v route=%s slots=%d defeats=%d hp=%d", e.floor, e.aiActor.goal, r.returning, e.busy(), r.nativeRouteID, w.freeBagSlots(e), r.defeats, e.char.HP)
			}
		}
		if e.floor != fishingOutskirts || e.aiActor.goal != "打猎攒口粮和补给钱" {
			t.Fatalf("missed hunting trip %d %s until=%v blocked=%v", e.floor, e.aiActor.goal, r.gateForageUntil.Sub(*now), w.residentLedgerActiveBlock(e, residentBlockGold))
		}
		if w.freeBagSlots(e) != 2 {
			t.Fatal("sold beyond two free slots")
		}
		for i := data.EquipSlots + 8; i < data.ItemSlots; i++ {
			if e.inv[i] == nil || !e.inv[i].QuestReward {
				t.Fatal("lost protected item")
			}
		}
	})
}
