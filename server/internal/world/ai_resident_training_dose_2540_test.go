package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestResidentTrainingDose2540(t *testing.T) {
	const first, second = data.ItemSlots - 2, data.ItemSlots - 1
	for _, tc := range []struct {
		name           string
		a, b           Item
		hp, mp         int
		wantUse        string
		wantHP, wantMP int
	}{
		{"two_cooked_one_bite", Item{ID: 12889, Merged: true}, Item{ID: 12889, Merged: true}, 599, 50, "hp", 2, 0},
		{"short_memo_small_first", Item{ID: 12888, Merged: true}, Item{ID: 12896, Merged: true}, 599, 50, "hp", 2, 0},
		{"short_memo_large_first", Item{ID: 12896, Merged: true}, Item{ID: 12888, Merged: true}, 599, 50, "hp", 2, 0},
		{"ordinary_meat_one_from_pile", Item{ID: 1234, Pile: 2}, Item{ID: 1234}, 599, 50, "hp", 3, 0},
		{"energy_and_loyalty_do_not_heal", Item{ID: 1512}, Item{ID: 1811}, 599, 50, "", 0, 1},
		{"stock_energy_only_at_existing_trigger", Item{ID: 1512}, Item{ID: 1811}, 599, 19, "mp", 0, 1},
		{"marked_and_modified_cooking_do_not_count", Item{ID: 12889, Merged: true, QuestReward: true}, Item{ID: 12888, Merged: true, Name: "保留"}, 599, 50, "", 0, 0},
		// Each mixed dish is tried both as an ordinary instance and as a
		// petMerge product. Neither starts a trip or issues a battle item command.
		{"mixed_meat_12531_is_explicit_only", Item{ID: 12531}, Item{ID: 12531, Merged: true}, 599, 50, "", 0, 0},
		{"dew_herb_1758_is_not_shared_safe_stock", Item{ID: 1758}, Item{ID: 1758}, 599, 50, "", 0, 0},
		{"mixed_meat_12532_is_explicit_only", Item{ID: 12532}, Item{ID: 12532, Merged: true}, 599, 50, "", 0, 0},
		{"mixed_meat_12533_is_explicit_only", Item{ID: 12533}, Item{ID: 12533, Merged: true}, 599, 50, "", 0, 0},
		{"mixed_meat_12575_is_explicit_only", Item{ID: 12575}, Item{ID: 12575, Merged: true}, 599, 50, "", 0, 0},
		{"mixed_meat_12741_is_explicit_only", Item{ID: 12741}, Item{ID: 12741, Merged: true}, 599, 50, "", 0, 0},
		{"battle_fish_with_meat_in_name_is_not_stock", Item{ID: 12705}, Item{ID: 12705, Merged: true}, 599, 50, "", 0, 0},
		{"field_fish_and_poison_with_meat_in_name_are_not_stock", Item{ID: 12510}, Item{ID: 12601}, 599, 50, "", 0, 0},
		{"single_meat_12891_with_outside_image_is_stock", Item{ID: 12891, Merged: true}, Item{ID: 12889, Merged: true}, 599, 50, "hp", 2, 0},
		{"old_plain_ration_keeps_scope_without_merged_waiver", Item{ID: 12530}, Item{ID: 12530, Merged: true}, 599, 50, "hp", 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, g := setup(t)
			for _, id := range []int{tc.a.ID, tc.b.ID, 1500, 1501, 2456, 2401, 2500} {
				if g.Items[id] == nil {
					t.Fatalf("missing fixture definition %d", id)
				}
			}
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.Rules.TurnTime = time.Hour
				p := w.aiActors.profiles[aiCompanionProfiles]
				e := w.placeAIActor(p, fishingOutskirts, 118, 663)
				if e == nil || e.pets == nil {
					t.Error("resident did not arrive with its roster")
					return
				}
				// No purchased/borrowed spirit or rider can hide the chosen dose.
				e.char.Level, e.char.Trans, e.char.HP, e.char.Gold = 7, 0, -1, 10000
				e.pets.Ride = -1
				e.inv = &inventory{
					data.EquipSlots:     {ID: 1500, QuestReward: true},
					data.EquipSlots + 1: {ID: 1501, Merged: true},
					data.EquipSlots + 2: {ID: 2456},
					data.EquipSlots + 3: {ID: 2401},
					data.EquipSlots + 4: {ID: 2500},
					data.EquipSlots + 5: {ID: 99999999},
					first:               &tc.a,
					second:              &tc.b,
				}
				if tc.a.ID == 1758 {
					for slot := data.EquipSlots + 6; slot < data.EquipSlots+9; slot++ {
						e.inv[slot] = &Item{ID: 1758}
					}
				}
				saved, a0, gold := *e.inv, tc.a, e.char.Gold
				payload := make(map[int]Item)
				for i, item := range saved {
					if item != nil {
						payload[i] = *item
					}
				}
				for _, slot := range []int{first, second} {
					if item := e.inv[slot]; item.Merged && plainPoolItem(item, g.Items[item.ID]) {
						t.Error("a cooking result was admitted to the existing plain pool")
					}
				}
				stock := w.residentDecisionState(e)
				if stock.Recovery != tc.wantHP || stock.Energy != tc.wantMP || stock.canResumeTraining() != (tc.wantHP >= 2) {
					t.Errorf("departure: HP/MP doses %d/%d ready=%t, want %d/%d ready=%t (state health=%d reserve=%d spirit=%t)",
						stock.Recovery, stock.Energy, stock.canResumeTraining(), tc.wantHP, tc.wantMP, tc.wantHP >= 2, stock.HP, stock.Reserve, stock.HealingSpirit)
				}
				area := g.Battle.AreaAt(e.floor, e.x, e.y)
				if area == nil || area.Index != 28 {
					t.Errorf("expected the resident's real fishing practice cell: %v", area)
					return
				}
				tr := &playerAssistTraining{step: 3, area: area.Index, destination: residentTrainingDestination{campaign: true, floor: area.Floor}}
				task := &playerAssistTask{state: "running", training: tr}
				run := &residentSharedAssist{entity: e, task: task}
				e.assistTask, p.resident.sharedAssist = task, run
				foe := &battle.Fighter{Slot: battle.EnemySlot(0), HP: 9999, MaxHP: 9999, Atk: 1, Def: 20, Tactics: "gu:1", Level: 10}
				w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, area)
				ft := e.fight
				if ft == nil || !w.residentSTWTraining(e) || !ft.b.F[ft.slot+5].Alive() {
					t.Error("missing original solo campaign binding or deployed pet")
					return
				}
				defer func() {
					if ft.room.timer != nil {
						ft.room.timer.Stop()
					}
				}()
				pair, turn := w.selectedTrainingPair(e), ft.room.turn
				me, pet := ft.b.F[ft.slot], ft.b.F[ft.slot+5]
				me.MaxHP, me.HP, me.MaxMP, me.MP, me.Ride = 1000, tc.hp, 100, tc.mp, nil
				pet.MaxHP, pet.HP = 1000, 1000
				ft.b.Surprised, ft.b.NoEnemyGuard, ft.b.GuardScale = -1, false, 1
				// These items can still be selected by the old fallback below
				// 50%. Test each ID separately without changing the safe-round input.
				if tc.a.ID == 12531 || tc.a.ID == 1758 {
					bag := e.inv
					e.inv, me.HP = &inventory{first: bag[first]}, 499
					safe := w.residentTurnRecovery(e, me, true)
					fallback := w.residentTurnRecovery(e, me, false)
					e.inv, me.HP = bag, tc.hp
					if safe != nil || fallback == nil || fallback.Kind != battle.UseItem ||
						fallback.ItemSlot != first || fallback.Target != me.Slot {
						t.Errorf("safe/fallback selection=%+v/%+v for %d", safe, fallback, tc.a.ID)
						return
					}
				}
				w.aiBattleCommands(e)
				if ft.cmd == nil {
					t.Error("no resident command")
					return
				}
				amount := 0
				if tc.wantUse != "" {
					kind, nominal := battle.ItemRecovery(g.Items[tc.a.ID].Argument)
					amount = nominal
					if kind != tc.wantUse || amount <= 0 || ft.cmd.Kind != battle.UseItem || ft.cmd.ItemSlot != first || ft.cmd.Target != me.Slot {
						t.Errorf("actual command=%+v, want %s in slot %d on self", ft.cmd, tc.wantUse, first)
						return
					}
				} else if ft.cmd.Kind == battle.UseItem || ft.cmd.Kind == battle.Escape {
					t.Errorf("ineligible stock changed this safe round: %+v", ft.cmd)
					return
				}
				if *e.inv != saved || me.HP != tc.hp || me.MP != tc.mp {
					t.Error("selection, before settlement, consumed a dose or changed HP/MP")
					return
				}
				for i, before := range payload {
					if *e.inv[i] != before {
						t.Errorf("selection mutated slot %d before settlement", i)
						return
					}
				}
				// Isolate the selected owner's action from a possible pet attack;
				// the original room, enemy AI, and item executor stay live.
				ft.petCmd = &battle.Command{Kind: battle.Guard, Target: -1}
				w.resolveTurn(ft.room)
				for i, item := range saved {
					if i != first && (e.inv[i] != item || item != nil && *item != payload[i]) {
						t.Errorf("unselected slot %d was changed", i)
					}
				}
				hpGain, mpGain := me.HP-tc.hp, me.MP-tc.mp
				switch tc.wantUse {
				case "hp":
					if hpGain < amount*9/10 || hpGain > amount*11/10 || mpGain != 0 {
						t.Errorf("real HP/MP delta %d/%d for nominal HP %d", hpGain, mpGain, amount)
					}
				case "mp":
					if mpGain < amount*9/10 || mpGain > amount*11/10 || hpGain != 0 {
						t.Errorf("real HP/MP delta %d/%d for nominal MP %d", hpGain, mpGain, amount)
					}
				default:
					if hpGain != 0 || mpGain != 0 {
						t.Errorf("unexpected recovery HP/MP %d/%d", hpGain, mpGain)
					}
				}
				switch {
				case tc.wantUse == "":
					if e.inv[first] != saved[first] || *saved[first] != a0 {
						t.Error("ineligible first slot consumed")
					}
				case a0.count() == 1:
					if e.inv[first] != nil {
						t.Error("the native executor did not remove the selected unit")
					}
				default:
					want := a0
					want.Pile--
					if e.inv[first] != saved[first] || *saved[first] != want {
						t.Error("the native executor did not decrement precisely one unit")
					}
				}
				if e.char.Gold != gold || e.fight != ft || ft.room.turn != turn+1 ||
					e.assistTask != task || p.resident.sharedAssist != run || task.training.step != 3 || w.selectedTrainingPair(e) != pair {
					t.Error("settlement rewrote protected stock, cash, lineup, or original step/room")
					return
				}
				after := w.residentDecisionState(e)
				wantHP, wantMP := tc.wantHP, tc.wantMP
				if tc.wantUse == "hp" {
					wantHP--
				}
				if tc.wantUse == "mp" {
					wantMP--
				}
				if after.Recovery != wantHP || after.Energy != wantMP {
					t.Errorf("next observation counts %d/%d, want %d/%d", after.Recovery, after.Energy, wantHP, wantMP)
				}
				w.aiBattleCommands(e)
				if ft.cmd == nil || ft.cmd.Kind == battle.UseItem || ft.cmd.Kind == battle.Escape ||
					e.assistTask != task || task.training.step != 3 {
					t.Errorf("next turn did not continue the same practice without redosing: %+v", ft.cmd)
					return
				}
				afterBag := *e.inv
				w.resolveTurn(ft.room)
				if e.fight != ft || ft.room.turn != turn+2 || e.assistTask != task || p.resident.sharedAssist != run ||
					task.training.step != 3 || *e.inv != afterBag || e.char.Gold != gold {
					t.Error("the next native turn failed to continue this task without another dose")
				}
			})
		})
	}
}

func TestResidentTrainingSupplyShortfall2540(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 65, 58)
		if e == nil {
			t.Error("resident did not arrive at the village")
			return
		}
		e.inv = &inventory{data.EquipSlots: {ID: 12889, Merged: true, QuestReward: true}, data.EquipSlots + 1: {ID: 1811}, data.EquipSlots + 2: {ID: 1512}}
		e.pets.Battle, e.pets.Ride = -1, -1
		hp, mp := w.maxHPMP(e)
		e.char.HP, e.char.MP = max(1, hp/3), mp
		tr := &playerAssistTraining{step: 3, area: 28, destination: residentTrainingDestination{campaign: true, floor: fishingOutskirts}}
		task := &playerAssistTask{state: "running", training: tr}
		run := &residentSharedAssist{entity: e, task: task}
		e.assistTask, p.resident.sharedAssist = task, run
		bag, marked, gold, beforeHP := *e.inv, *e.inv[data.EquipSlots], e.char.Gold, e.char.HP
		state := w.residentDecisionState(e)
		if state.Recovery != 0 || state.canResumeTraining() {
			t.Errorf("protected stock reported as usable: %d, ready=%t", state.Recovery, state.canResumeTraining())
		}
		if !w.stepTrainingCycle(e, task) || !tr.clinic || e.assistTask != task || p.resident.sharedAssist != run || tr.step != 3 {
			t.Error("shortfall did not divert the same task to its native clinic hold")
		}
		if *e.inv != bag || *bag[data.EquipSlots] != marked || e.char.Gold != gold || e.char.HP != beforeHP || e.fight != nil {
			t.Error("choosing self-rescue treated, paid, fought, or spent the protected dose")
		}
	})
}

func TestResidentTrainingKitUsableBottles2540(t *testing.T) {
	plain, marked := Item{ID: 1512}, Item{ID: 1512, QuestReward: true}
	for _, tc := range []struct {
		name                    string
		bag                     []Item
		usable, legacy, free    int
		budgetPrices, coinShort int
		wantUnits               int // -1: the original 42-free-slot arms, limited by the native price
		closed                  bool
	}{
		{"three_marked_refill", []Item{marked, marked, marked}, 0, 3, 42, 0, 0, -1, false},
		{"three_ordinary_no_refill", []Item{plain, plain, plain}, 3, 3, 42, 0, 0, 0, false},
		{"two_ordinary_plus_one_marked_refill", []Item{plain, plain, marked}, 2, 3, 42, 0, 0, -1, false},
		{"three_ordinary_plus_one_marked_no_refill", []Item{plain, plain, plain, marked}, 3, 4, 41, 0, 0, 0, false},
		{"closed_hold_keeps_old_count", []Item{marked, marked, marked}, 0, 3, 42, 0, 0, 0, true},
		{"twenty_free_buys_four", []Item{marked, marked, marked}, 0, 3, 20, 0, 0, 4, false},
		{"twenty_one_free_buys_five", []Item{marked, marked, marked}, 0, 3, 21, 0, 0, 5, false},
		{"wide_budget_exactly_four", []Item{marked, marked, marked}, 0, 3, 42, 4, 0, 4, false},
		{"wide_budget_one_coin_below_four", []Item{marked, marked, marked}, 0, 3, 42, 4, 1, 3, false},
		{"wide_budget_one_coin_below_three", []Item{marked, marked, marked}, 0, 3, 42, 3, 1, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, g := setup(t)
			if g.Items[1001] == nil || g.Items[1512] == nil {
				t.Fatal("missing native healing armor or 1512")
			}
			finished := false
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				p := w.aiActors.profiles[aiCompanionProfiles]
				e := w.placeAIActor(p, fishingClinic, 14, 7)
				if e == nil || e.pets == nil {
					t.Error("resident did not arrive at the clinic with its roster")
					return
				}
				e.char.Level, e.char.Trans, e.char.Gold, e.char.MP = 32, 0, 10000, 0
				e.pets.Battle, e.pets.Ride = -1, -1 // avoid the separate loyalty gate
				e.inv = &inventory{data.SlotBody: w.newItem(g.Items[1001])}
				e.char.HP, _ = w.maxHPMP(e)
				for i, item := range tc.bag {
					e.inv[data.EquipSlots+i] = &item
				}
				for i := len(tc.bag); i < data.BagSlots-tc.free; i++ {
					e.inv[data.EquipSlots+i] = &Item{ID: 1001, QuestReward: true} // protected non-recovery filler
				}
				if free := w.freeBagSlots(e); free != tc.free {
					t.Errorf("fixture free slots=%d, want %d", free, tc.free)
					return
				}
				if !w.residentHasHealingSpirit(e) {
					t.Error("the native armor did not provide a healing spirit")
					return
				}
				tr := &playerAssistTraining{step: 3, area: 28, destination: residentTrainingDestination{campaign: true, floor: fishingOutskirts}}
				task := &playerAssistTask{state: "running", training: tr}
				run := &residentSharedAssist{entity: e, task: task, closed: tc.closed}
				e.assistTask, p.resident.sharedAssist = task, run
				if stock := w.residentDecisionState(e); stock.Energy != tc.usable || !stock.HealingSpirit {
					t.Errorf("decision stock=%d spirit=%t, want %d and a healing spirit", stock.Energy, stock.HealingSpirit, tc.usable)
				}
				if bottles, need := trainingBottles(w, e), w.energyShortfall(e, 80); bottles != tc.legacy || need != 80-60*tc.legacy {
					t.Errorf("non-STW policies changed: legacy bottles=%d shortfall=%d", bottles, need)
				}
				budget := w.residentDiscretionaryGold(e) / 4
				offer := w.energySupplyOffer(e, fishingClinic, budget, 80, 2)
				if offer.shop == nil || offer.good.price <= 0 || !residentCounter(offer.shop).reached(e.x, e.y) {
					t.Error("missing the live clinic's affordable offer at the original counter")
					return
				}
				price := offer.good.price
				if tc.budgetPrices > 0 {
					limit := tc.budgetPrices*price - tc.coinShort
					e.char.Gold = w.residentProtectedGold(e) + 4*limit
					budget = w.residentDiscretionaryGold(e) / 4
					// The tight budget must still give the same shop and good;
					// refusing a too-small batch is not a missing-offer test.
					limited := w.energySupplyOffer(e, fishingClinic, budget, 80, 2)
					if budget != limit || limited.shop != offer.shop || limited.good.def != offer.good.def || limited.good.price != price {
						t.Error("tight budget did not preserve the original live quote")
						return
					}
				}
				if tc.budgetPrices == 0 && tc.wantUnits > 0 && budget/price < 5 {
					t.Error("the slot-bound controls must be able to afford at least five units")
					return
				}
				wantUnits := tc.wantUnits
				if wantUnits < 0 {
					// 42 free slots reserve 16, giving 26 before the actual
					// affordability cap. offer.count is only a suggestion.
					wantUnits = min(26, budget/price)
					if wantUnits <= 4 {
						t.Error("the original wide-bag arm must distinguish the old four-unit expectation")
						return
					}
				}
				snapshotItems := func() (items [data.ItemSlots]Item) {
					for slot, item := range e.inv {
						if item != nil {
							items[slot] = *item
						}
					}
					return items
				}
				before, originalItems := *e.inv, snapshotItems()
				gold, hp, mp := e.char.Gold, e.char.HP, e.char.MP
				wantBuy := wantUnits > 0
				if acted := w.stepTrainingKit(e, task); acted != wantBuy || tr.stocked != wantBuy {
					t.Errorf("same-step refill acted=%t stocked=%t, want %t", acted, tr.stocked, wantBuy)
				}
				purchased := 0
				for slot, item := range e.inv {
					if old := before[slot]; old != nil {
						if item != old || *item != originalItems[slot] {
							t.Errorf("refill changed original item at slot %d", slot)
						}
					} else if item != nil {
						def, kind := w.residentTrainingDose(e, slot)
						if def != offer.good.def || kind != "mp" {
							t.Errorf("bought an unusable or different item: %d (kind=%q)", item.ID, kind)
						}
						purchased += item.count()
					}
				}
				if spent, free := gold-e.char.Gold, w.freeBagSlots(e); purchased != wantUnits || spent != wantUnits*price || free != tc.free-wantUnits {
					t.Errorf("native purchase units=%d spent=%d free=%d, want %d/%d/%d", purchased, spent, free, wantUnits, wantUnits*price, tc.free-wantUnits)
				}
				if after := w.residentDecisionState(e).Energy; after != tc.usable+wantUnits {
					t.Errorf("usable bottles after refill=%d, want %d", after, tc.usable+wantUnits)
				}
				afterBag, afterItems, afterGold := *e.inv, snapshotItems(), e.char.Gold
				if w.stepTrainingKit(e, task) || *e.inv != afterBag || snapshotItems() != afterItems || e.char.Gold != afterGold {
					t.Error("the next kit check bought a second batch")
				}
				if e.assistTask != task || p.resident.sharedAssist != run || task.state != "running" || tr.step != 3 ||
					tr.clinic || e.char.HP != hp || e.char.MP != mp || e.fight != nil {
					t.Error("restocking changed the original task/step or treated/fought")
				}
				finished = true
			})
			if !finished && !t.Failed() {
				t.Error("world callback ended before checking its result")
			}
		})
	}
}
