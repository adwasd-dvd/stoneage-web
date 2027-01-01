package world

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Use the resident route from TestTrainingDefeat: actual campaign, recall,
// nurse and lower stop. The streak input is prior history, not a forced
// returning flag. A forced down and a controlled enemy-round loss prove
// settlement, not the rate of spontaneous defeats.
func TestResidentTrainingDefeatResumeDose2540(t *testing.T) {
	testResidentTrainingDefeatResumeDose2540(t, false, false)
}

// The live startup order is LoadAIActors, then EnableAIResidentExpeditions,
// then the first task. Opening expeditions only for the second fight misses
// the adaptive danger report on the first loss.
func TestResidentTrainingFirstDefeatWithExpeditions2540(t *testing.T) {
	testResidentTrainingDefeatResumeDose2540(t, true, false)
}

func TestResidentTrainingDefeatReturnOwnership2540(t *testing.T) {
	testResidentTrainingDefeatResumeDose2540(t, true, true)
}

func testResidentTrainingDefeatResumeDose2540(t *testing.T, earlyExpeditions, returnControls bool) {
	t.Helper()
	plain, quest, merged := Item{ID: 1512}, Item{ID: 1512, QuestReward: true}, Item{ID: 1512, Merged: true}
	type defeatCase struct {
		name                    string
		stock                   Item
		prior                   int
		buy, hp, round          bool
		noZone, explicitReturn  bool
		returnInClinic, petWins bool
	}
	cases := []defeatCase{
		{name: "first_down_quest_1512_refills", stock: quest, buy: true},
		{name: "first_enemy_round_plain_1512_no_refill", stock: plain, round: true},
		{name: "streak_quest_1512_refills", stock: quest, prior: 1, buy: true},
		{name: "streak_merged_1512_refills", stock: merged, prior: 1, buy: true},
		{name: "streak_pure_mp_meat_not_bottles", stock: Item{ID: 1240}, prior: 1, buy: true},
		{name: "streak_plain_bottles_no_refill", stock: plain, prior: 1},
		{name: "streak_safe_hp_cooking", stock: plain, prior: 1, hp: true},
		{name: "explicit_rest_return_not_resume", stock: plain, explicitReturn: true},
		{name: "no_lower_zone_closes_once", stock: quest, noZone: true},
	}
	if earlyExpeditions {
		cases = []defeatCase{
			{name: "first_enemy_round_mp_meat_1240_refills", stock: Item{ID: 1240}, buy: true, round: true},
			{name: "first_enemy_round_plain_1512_no_refill", stock: plain, round: true},
		}
	}
	if returnControls {
		cases = []defeatCase{
			{name: "independent_rest_between_loss_and_nurse", stock: plain, round: true, returnInClinic: true},
			{name: "two_wins_with_pet_downs_keep_return", stock: plain, petWins: true},
		}
	}
	var startClock time.Time
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, _, game := trainingCampaignTestWorld(t)
			for _, id := range []int{1001, 1240, 1512, 12889} {
				if game.Items[id] == nil {
					t.Fatalf("missing training dose fixture definition %d", id)
				}
			}
			if kind, amount := battle.ItemRecovery(game.Items[1240].Argument); kind != "mp" || amount <= 0 || !strings.Contains(game.Items[1240].Name, "肉") {
				t.Fatal("1240 is not the existing pure-MP meat control")
			}
			checked := false
			w.Do(func() {
				const doseSlot, hpSlot = data.ItemSlots - 3, data.ItemSlots - 4
				if earlyExpeditions {
					rng := w.rnd
					w.rnd = rand.New(rand.NewPCG(2540, 1))
					defer func() { w.rnd = rng }()
				}
				e := contractTestResident(t, w, fishingVillage, 65, 58)
				if earlyExpeditions {
					w.EnableAIResidentExpeditions()
					if !w.aiActors.expeditions || !w.aiActors.adaptiveTraining {
						t.Error("startup did not enable adaptive resident training before dispatch")
						return
					}
				}
				prepareSharedAssistResident(w, e)
				w.Rules.TurnTime = time.Hour
				e.char.Hometown, e.char.Elder = 1, -1
				e.char.Level, e.char.Trans, e.char.Charm, e.char.Gold = 34, 0, 100, 20000
				e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 100, 100, 100, 100
				e.pets = &petBag{Ride: -1, Battle: -1}
				e.inv[data.SlotBody] = w.newItem(game.Items[1001])
				for at := doseSlot; at < data.ItemSlots; at++ {
					e.inv[at] = &Item{ID: 1512}
				}
				e.char.HP, e.char.MP = w.maxHPMP(e)
				if !w.residentHasHealingSpirit(e) {
					t.Error("missing native healing spirit")
					return
				}
				now, clock := w.now(), w.now
				if earlyExpeditions {
					if startClock.IsZero() {
						startClock = now
					}
					now = startClock
				}
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				r := e.aiActor.resident
				if !tc.noZone {
					until := now.Add(20 * time.Minute)
					r.downGuard.blocked = map[int]time.Time{72: until, 78: until}
				}
				if !w.startResidentSharedGoal(e, proto.AssistTaskControl{Action: "start", ID: trainingCampaignID, TrainGoals: []int{38, 0, 0, 0, 0, 0}}, "练级", nil) {
					t.Error("resident dispatch rejected")
					return
				}
				task, run := e.assistTask, r.sharedAssist
				tr := task.training
				goals, pair := tr.destination.goals, w.selectedTrainingPair(e)
				if run == nil || run.task != task || goals == nil {
					t.Error("missing original task/goal owner")
					return
				}
				targets, pets := goals.target, goals.pets
				tr.gearLevel = e.char.Level // Hold equipment constant; no unrelated gear shopping.
				held := func() bool {
					return e.assistTask == task && r.sharedAssist == run && !run.closed && task.training == tr &&
						tr.destination.goals == goals && goals.target == targets && goals.pets == pets && w.selectedTrainingPair(e) == pair
				}
				tick := func() {
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.tickPlayerAssistTasks()
				}
				arrived := func(prev int) bool {
					area := game.Battle.AreaAt(e.floor, e.x, e.y)
					return area != nil && tr.area != 0 && tr.area == area.Index && area.Index != prev && !tr.clinic
				}
				for n := 0; n < 900 && held() && task.state == "running" && !arrived(0); n++ {
					tick()
				}
				first := 337
				if tc.noZone {
					first = 72
				}
				if !arrived(0) || !held() || task.state != "running" || tr.area != first || r.returning {
					t.Error("missing first live training stop", tr.area, e.floor, task.state, task.detail)
					return
				}
				// Leave the initial outward trip identical before splitting the
				// two stocks at the same stop. A pre-departure purchase would
				// erase the empty usable-stock side of the first-loss comparison.
				for at := doseSlot; at < data.ItemSlots; at++ {
					item := tc.stock
					e.inv[at] = &item
				}
				if tc.hp || tc.explicitReturn {
					e.inv[hpSlot] = &Item{ID: 12889, Merged: true}
				}
				bag := *e.inv
				if !earlyExpeditions {
					r.defeats = tc.prior // Seed only the pre-campaign streak count.
				}
				if !tc.noZone {
					now = now.Add(20 * time.Minute)
				}
				startFight := func(foe *battle.Fighter) *fight {
					area := game.Battle.AreaAt(e.floor, e.x, e.y)
					if foe == nil {
						e.noenemy = 0
						w.startBattle(e, area)
						e.noenemy = 10000
					} else {
						w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, area)
					}
					if ft := e.fight; ft != nil && e.trainingBattle(ft) == task {
						return ft
					}
					t.Error("missing native battle for the original training task", tr.area)
					return nil
				}
				if earlyExpeditions {
					want := 3
					if tc.buy {
						want = 0
					}
					if r.defeats != 0 || tr.session.losses != 0 || tr.retreats != 0 || tr.visits != 0 || r.returning ||
						len(w.residentAreaLosses[first]) != 0 || r.training.known[first].UnsafeLoadout != nil ||
						e.residentSTWTrainingTask() != tr || trainingBottles(w, e) != 3 || w.residentSTWTrainingBottles(e) != want {
						t.Error("first-loss inputs are not the same clean hold with legacy stock 3 and the expected usable stock", tc.stock.ID, want, r.defeats, tr.session.losses)
						return
					}
				}
				if tc.petWins {
					template := w.residentTemplateEnemy(161)
					if template == nil {
						t.Error("missing native battle pet template")
						return
					}
					pet := w.residentLevelOnePet(template, e.char.ID)
					if pet == nil {
						t.Error("missing native battle pet fixture")
						return
					}
					e.pets.Pets[0] = pet
					for win := 1; win <= 2; win++ {
						pet.HP, pet.VariableAI = w.petMaxHP(pet), 10000
						e.pets.Battle = 0
						pair = w.selectedTrainingPair(e)
						foe := &battle.Fighter{Slot: battle.EnemySlot(0), HP: 100, MaxHP: 100, Atk: 1, Level: 20}
						ft := startFight(foe)
						if ft == nil {
							return
						}
						if ft.room.timer != nil {
							defer ft.room.timer.Stop()
						}
						fighter := ft.b.F[ft.slot+5]
						if ft.pet != 0 || fighter == nil || !fighter.Alive() {
							t.Error("fixture did not start the actual battle pet")
							return
						}
						foe.HP, fighter.HP = 0, 0
						w.endBattle(ft.room, 0)
						sample := r.training.known[first]
						if !held() || tr.wins != win || tr.session.petDown != win || tr.session.losses != 0 ||
							r.defeats != 0 || tr.clinic || tr.visits != 0 || r.returning != (win == 2) ||
							(win == 1 && (sample.PetDownAt.IsZero() || sample.UnsafeLoadout != nil)) ||
							(win == 2 && (!sample.UnsafePetLoss || sample.UnsafeLoadout == nil || e.residentSTWTrainingTask() != nil)) {
							t.Error("winning pet-down protection changed", win, tr.wins, tr.session, r.defeats, r.returning, sample)
							return
						}
						now = now.Add(30 * time.Minute) // Within the repeated winning-pet-loss window.
					}
					checked = true
					return
				}
				if tc.round {
					ft := startFight(&battle.Fighter{Slot: battle.EnemySlot(0), HP: 9999, MaxHP: 9999, Atk: 120, Quick: 80, Level: 34})
					if ft == nil {
						return
					}
					initial := ft.initialTrainingLoadout
					if earlyExpeditions {
						defer func() {
							if ft.room.timer != nil {
								ft.room.timer.Stop()
							}
						}()
						if initial == nil || !w.residentSTWTraining(e) {
							t.Error("first room was not the same adaptive shared-training encounter")
							return
						}
					}
					me := ft.b.F[ft.slot]
					me.HP, me.Def = 1, 0 // Low-health input; only Resolve can actually knock this fighter down.
					ft.b.Surprised, ft.b.NoEnemyGuard = -1, true
					for n := 0; n < 8 && e.fight == ft; n++ {
						ft.cmd = &battle.Command{Kind: battle.Guard, Target: -1}
						w.resolveTurn(ft.room)
					}
					if me.HP > 0 || me.Flown || e.fight != nil {
						if ft.room.timer != nil {
							ft.room.timer.Stop()
						}
						t.Error("controlled enemy round did not resolve an ordinary down", me.HP, me.Flown)
						return
					}
					if earlyExpeditions {
						losses, sample := w.residentAreaLosses[first], r.training.known[first]
						if r.defeats != 1 || sample.UnsafeLoadout != initial || len(losses) != 1 ||
							losses[0].at != now || losses[0].loadout != *initial || losses[0].party != 1 {
							t.Error("missing adaptive risk evidence from this first enemy-round loss, not the two-loss trigger", r.defeats, len(losses), r.returning)
							return
						}
						// The risk observation is required; the return bit need not
						// remain set after the same task is ready to depart again.
						t.Logf("first native defeat: adaptive risk recorded for area %d, streak=%d, returning=%t", first, r.defeats, r.returning)
					}
				} else {
					ft := startFight(nil)
					if ft == nil {
						return
					}
					ft.b.F[ft.slot].HP = 0 // Same forced outcome as TestTrainingDefeat/resident.
					w.endBattle(ft.room, 1)
				}
				if !held() || task.state != "running" || tr.session.losses != 1 || tr.wins != 0 || !tr.clinic ||
					tr.avoid != first || tr.retreats != 1 || e.fight != nil || e.char.HP != 1 || r.defeats != tc.prior+1 {
					t.Error("native defeat did not keep the task and hand it to its own clinic", task.detail, r.defeats, r.returning)
					return
				}
				if tc.returnInClinic {
					if r.returning || e.residentSTWTrainingTask() != nil {
						t.Error("the unfinished clinic leg must own the retreat without granting STW eligibility", r.returning)
						return
					}
					if !w.setResidentIntent(e, "rest", "独立返村补给") || !r.returning || !held() {
						t.Error("could not start an independent return before treatment", r.returning)
						return
					}
				}
				var buys, boughtID int
				var nurseSeen bool
				for n := 0; n < 900 && held() && task.state == "running" && !arrived(first); n++ {
					clinic, from := tr.clinic, e.floor
					gold, step, old := e.char.Gold, tr.step, *e.inv
					var offer residentSupplyPurchase
					var budget, free int
					if !clinic && from == fishingClinic {
						free, budget = w.freeBagSlots(e), w.residentDiscretionaryGold(e)/4
						offer = w.energySupplyOffer(e, fishingClinic, budget, 80, 2)
					}
					tick()
					if clinic && !tr.clinic {
						hp, _ := w.maxHPMP(e)
						if nurseSeen || from != fishingClinic || tr.visits != 1 || tr.session.paidVisits != 1 || tr.session.fees <= 0 ||
							gold-e.char.Gold != tr.session.fees || (e.char.HP != -1 && e.char.HP != hp) || *e.inv != old {
							t.Error("nurse settlement not isolated from travel, restock or a second visit", tr.session, gold-e.char.Gold, e.char.HP)
							return
						}
						nurseSeen = true
						if tc.returnInClinic {
							if !held() || task.state != "running" || !r.returning || e.residentSTWTrainingTask() != nil ||
								tr.session.losses != 1 || tr.retreats != 1 || *e.inv != bag || e.fight != nil {
								t.Error("nurse cleared an independent return or touched retained assets", r.returning, tr.session)
								return
							}
							checked = true
							return
						}
						if earlyExpeditions {
							t.Logf("first nurse clearance: task held=%t, returning=%t, eligible=%t, legacy=%d, usable=%d", held(), r.returning,
								e.residentSTWTrainingTask() == tr, trainingBottles(w, e), w.residentSTWTrainingBottles(e))
						}
						if !tc.noZone && e.residentSTWTrainingTask() != tr {
							t.Errorf("first post-nurse gate rejected the same outbound task: area=%d returning=%t", first, r.returning)
						}
					}
					if from != fishingClinic || clinic || *e.inv == old && e.char.Gold == gold {
						continue
					}
					if !tc.buy || buys != 0 || !nurseSeen || !held() || step != tr.step || offer.shop == nil || offer.good.price <= 0 {
						t.Error("unexpected/second clinic purchase, or purchase changed the original step", tr.step, e.char.Gold)
						return
					}
					units := 0
					for slot, item := range e.inv {
						if old[slot] == nil && item != nil {
							def, kind := w.residentTrainingDose(e, slot)
							if def != offer.good.def || kind != "mp" {
								t.Error("clinic purchase was not a usable bottle", item.ID, kind)
								return
							}
							units += item.count()
						} else if item != old[slot] {
							t.Error("clinic changed an already occupied slot", slot)
							return
						}
					}
					want := min(max(free-16, min(4, free-3)), budget/offer.good.price)
					if units != want || units <= 2 || gold-e.char.Gold != units*offer.good.price || w.freeBagSlots(e) != free-units || !tr.stocked {
						t.Error("clinic did not settle one exact batch and price", units, want, gold-e.char.Gold)
						return
					}
					buys, boughtID = 1, offer.good.def.ID
				}
				for slot := doseSlot; slot < data.ItemSlots; slot++ {
					if e.inv[slot] != bag[slot] || *e.inv[slot] != tc.stock {
						t.Error("initial stock changed before battle selection", slot)
						return
					}
				}
				if !held() || !nurseSeen {
					t.Error("lost original hold or never recovered at the nurse", e.floor, tr.visits, task.detail)
					return
				}
				if tc.noZone {
					if task.state != "paused" || !strings.Contains(task.detail, "没有可用的低等级") || !w.trainingBase(e) ||
						buys != 0 || e.residentSTWTrainingTask() != nil || e.fight != nil {
						t.Error("no-zone control did not stop at the original safe hold", task.detail, e.floor)
						return
					}
					gold, inv, step := e.char.Gold, e.inv.String(), tr.step
					// Use the plan-layer cancel, not run.closed = true or a new start.
					if !w.cancelResidentSharedAssist(e, run, "无区交回") || !run.closed || r.sharedAssist != nil || e.assistTask == task ||
						w.cancelResidentSharedAssist(e, run, "重复交回") {
						t.Error("handback was not terminal and idempotent")
						return
					}
					tick()
					if e.residentSTWTrainingTask() != nil || e.inv.String() != inv || e.char.Gold != gold || tr.step != step || e.fight != nil {
						t.Error("closed task spent or ran another training step")
					}
					checked = true
					return
				}
				if !arrived(first) || task.state != "running" || tr.retreats != 1 || tr.session.losses != 1 {
					t.Error("never departed to a different live stop with the same task", tr.area, task.detail)
					return
				}
				level := func(area int) int {
					for _, stop := range trainingTransportStops {
						if stop.encounter == area {
							return stop.level
						}
					}
					return 0
				}
				if level(tr.area) == 0 || level(tr.area) >= level(first) {
					t.Error("retry did not use a lower native training zone", first, tr.area)
					return
				}
				if tc.explicitReturn {
					oldFloor, gold := e.floor, e.char.Gold
					if !w.setResidentIntent(e, "rest", "独立返村补给") || !r.returning || e.residentSTWTrainingTask() != nil {
						t.Error("a genuine rest intent still receives STW training authority")
						return
					}
					w.returnFromTraining(e)
					if e.floor == oldFloor || !w.trainingBase(e) || e.residentSTWTrainingTask() != nil ||
						!held() || e.char.Gold != gold || e.inv[hpSlot] != bag[hpSlot] || *e.inv[hpSlot] != (Item{ID: 12889, Merged: true}) {
						t.Error("genuine return failed or spent the reserved battle dose")
					}
					checked = true
					return
				}
				if (buys == 1) != tc.buy {
					t.Errorf("same-task refill visits=%d, want buy=%t", buys, tc.buy)
				}
				t.Logf("settled %d campaign loss, %d nurse visit, area %d -> %d, refill batches %d, returning=%t",
					tr.session.losses, tr.visits, first, tr.area, buys, r.returning)
				if !earlyExpeditions {
					w.EnableAIResidentExpeditions() // Use the shipping safe-turn selector, not residentSTWDose directly.
				}
				ft := startFight(&battle.Fighter{Slot: battle.EnemySlot(0), HP: 9999, MaxHP: 9999, Atk: 1, Def: 20, Tactics: "gu:1", Level: 10})
				if ft == nil {
					return
				}
				defer func() {
					if ft.room.timer != nil {
						ft.room.timer.Stop()
					}
				}()
				if !w.residentSTWTraining(e) {
					t.Error("new room at the selected stop did not bind the same safe training task")
				}
				me := ft.b.F[ft.slot]
				me.HP, me.MaxHP, me.MP, me.MaxMP, me.Ride = 1000, 1000, 19, 200, nil
				ft.b.Surprised, ft.b.NoEnemyGuard, ft.b.GuardScale = -1, false, 1
				wantSlot, wantKind, wantID := doseSlot, "mp", 1512
				if tc.hp {
					me.HP, me.MP = 599, 40
					wantSlot, wantKind, wantID = hpSlot, "hp", 12889
				} else if tc.buy {
					wantSlot, wantID = -1, boughtID
					for slot := data.EquipSlots; slot < hpSlot; slot++ {
						if item := e.inv[slot]; item != nil && item.ID == boughtID && !item.QuestReward && !item.Merged {
							wantSlot = slot
							break
						}
					}
				}
				before, gold, step, turn := e.inv.String(), e.char.Gold, tr.step, ft.room.turn
				hp, mp := me.HP, me.MP
				w.aiBattleCommands(e)
				if wantSlot < 0 || ft.cmd == nil || ft.cmd.Kind != battle.UseItem || ft.cmd.ItemSlot != wantSlot || ft.cmd.ItemID != wantID || ft.cmd.Target != me.Slot {
					t.Errorf("resumed native command=%+v, want %s id=%d at %d; wrong command not settled", ft.cmd, wantKind, wantID, wantSlot)
					return
				}
				if e.inv.String() != before || me.HP != hp || me.MP != mp || e.char.Gold != gold {
					t.Error("selecting the dose changed resources before settlement")
					return
				}
				kind, nominal := battle.ItemRecovery(game.Items[wantID].Argument)
				if kind != wantKind || nominal <= 0 {
					t.Error("dose fixture effect mismatch", kind, nominal)
					return
				}
				// Serialize expected bag with exactly one unit removed; no real mutation.
				wantBag := *e.inv
				item := *wantBag[wantSlot]
				if item.count() == 1 {
					wantBag[wantSlot] = nil
				} else {
					item.Pile--
					wantBag[wantSlot] = &item
				}
				w.resolveTurn(ft.room)
				gain, other := me.MP-mp, me.HP-hp
				if tc.hp {
					gain, other = me.HP-hp, me.MP-mp
				}
				if gain < nominal*9/10 || gain > nominal*11/10 || gain <= 0 || other != 0 || e.inv.String() != wantBag.String() ||
					e.char.Gold != gold || !held() || tr.step != step || e.fight != ft || ft.room.turn != turn+1 {
					t.Error("real dose did not settle exactly one item and the intended recovery in the same step", gain, other, nominal)
					return
				}
				w.aiBattleCommands(e)
				if ft.cmd == nil || ft.cmd.Kind == battle.UseItem || ft.cmd.Kind == battle.Escape || !held() || tr.step != step ||
					e.inv.String() != wantBag.String() || e.char.Gold != gold {
					t.Error("the next normal decision redosed, quit or changed the same step", ft.cmd)
				}
				checked = true
			})
			if w.Panics() != 0 || !checked && !t.Failed() {
				t.Fatal("World callback did not reach the case's final checkpoint")
			}
		})
	}
}
