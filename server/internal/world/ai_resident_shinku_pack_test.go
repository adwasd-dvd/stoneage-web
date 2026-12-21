package world

import (
	"fmt"
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func setupShinkuPacking(t *testing.T, w *World, game *data.Game) (*entity, *time.Time) {
	t.Helper()
	e, now, _ := waitCapResident(t, w, false)
	w.aiActors.workLedger = residentLedgerOn
	e.aiActor.resident.training.gateLayover = false
	e.setEventDone(4)
	e.setEventNow(40)
	e.char.Level, e.char.HP, e.char.Gold = 85, -1, 30000
	pet := w.petAt(e, e.pets.Battle)
	pet.Level, pet.VariableAI = 80, 10000
	pet.HP = w.petMaxHP(pet)
	e.inv = &inventory{}
	w.addItem(e.inv, w.newItem(w.playerFeatherOfferAt(e, fishingVillage, 30502).good.def))
	for range 2 {
		w.addItem(e.inv, w.newItem(game.Items[1234]))
	}
	for w.freeBagSlots(e) > 3 {
		it := w.newItem(game.Items[11899])
		it.QuestReward = true
		it.Pile = w.inventoryPileLimit(e)
		w.addItem(e.inv, it)
	}
	return e, now
}

func TestResidentShinkuPackingGuards(t *testing.T) {
	for _, mode := range []string{"plain", "enough", "reward", "reserved", "modified", "limit", "reassigned", "cancel", "expired", "shadow", "wrong-script", "death", "held-reward", "short", "freight", "after-pack"} {
		t.Run(mode, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				e, now := setupShinkuPacking(t, w, game)
				plan := activityPlanByID(t, "shinku-cave")
				program := &activities.Script{ID: "test-shinku", Title: plan.Title, Code: [][]string{{"activity", plan.ID}}}
				w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: program}
				r := e.aiActor.resident
				bid := residentBid{Goal: "quest", Quest: plan.ID, Script: program.ID}
				r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
				const a = data.EquipSlots + 1
				switch mode {
				case "enough":
					e.inv[data.ItemSlots-4] = nil
				case "reward":
					e.inv[a].QuestReward = true
				case "reserved":
					r.workLedger = &residentWorkLedger{Life: e.char.ID, Blocked: []residentWorkBlock{{Key: "script:next", Reason: residentBlockItem, NeedItem: activities.ContractItem{ID: 1234}, RetryAfter: now.Add(time.Hour)}}}
				case "modified":
					e.inv[a].Merged = true
				case "limit":
					e.inv[a].Pile = w.inventoryPileLimit(e)
				case "reassigned":
					r.intent.Ranking[0].Quest = "ruri-cave"
				case "cancel":
					r.intent = residentIntent{}
				case "expired":
					r.intent.Until = *now
				case "shadow":
					w.aiActors.workLedger = residentLedgerShadow
				case "wrong-script":
					r.intent.Ranking[0].Script = "other"
				case "death":
					r.scriptExperience = map[string]residentScriptExperience{program.ID: {Deaths: 1, Until: now.Add(time.Minute)}}
				case "held-reward":
					e.inv[data.EquipSlots].QuestReward = true
				case "short":
					e.char.Gold = w.residentProtectedGold(e) + w.residentTravelWorkingGold(e, plan) + 7499
				case "freight":
					r.credit.FreightStake = 100
				}
				before, gold := e.inv.String(), e.char.Gold
				q, ok := w.residentQuestTravelQuote(e, plan)
				if before != e.inv.String() || ok != (mode != "short") || mode == "short" && q.goldGap == nil {
					t.Error("unexpected quote or inventory change")
					return
				}
				e.stepTokens = StepBurst
				w.stepResidentQuestTravel(e, plan)
				if e.char.Gold != gold {
					t.Error("spent before reaching counter")
				}
				if mode != "plain" && mode != "after-pack" {
					if e.inv.String() != before {
						t.Error("changed protected inventory")
					}
					return
				}
				if w.freeBagSlots(e) != 4 || w.countItem(e, 1234) != 2 {
					t.Error("missing or lossy merge")
					return
				}
				if mode == "after-pack" {
					r.intent = residentIntent{}
					*now = now.Add(2 * time.Second)
					if w.stepResidentSelectedSkill(e) || e.char.Gold != gold || r.script != nil {
						t.Error("continued a cancelled trip")
					}
				}
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}

// Start with the hand-in ticket, then use the real shop, flight and NPC.
// The corridor encounter is synthetic. Combat settles the three drops.
func TestResidentShinkuPackingTrip(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the native script catalog")
	}
	for _, seed := range []uint64{32, 47, 81, 119} {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				w.rnd = rand.New(rand.NewPCG(seed, 99))
				e, now := setupShinkuPacking(t, w, game)
				w.Rules.EncounterRate, w.Rules.DropRate = 0, 1
				if _, err := w.LoadAIResidentScripts(catalog); err != nil {
					t.Error(err)
					return
				}
				e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex, e.char.MP = 800, 500, 1500, 400, 100
				pet := w.petAt(e, e.pets.Battle)
				pet.Str, pet.Tgh, pet.Vital = 15000, 12000, 10000
				pet.HP = w.petMaxHP(pet)
				npc := w.residentActivityNPC(activities.Route{Floor: 20309, Action: "exchange", Mobile: true, NPC: "giiru/event/sink/sink01"})
				if npc == nil {
					t.Error("missing Phoenix")
					return
				}
				w.exMoveNpc(npc, 20309, 46, 45)
				heal := game.Items[24138]
				e.inv[data.EquipSlot(heal.Type)] = w.newItem(heal)
				const id = "shinku-cave"
				p, r := e.aiActor, e.aiActor.resident
				ticket := e.inv[data.EquipSlots]

				// The competing shell and Shinzo errands are already satisfied.
				shell := w.newItem(game.Items[2414])
				e.inv[data.EquipSlots+3] = shell
				e.setEventDone(69)
				e.setEventDone(56)
				e.setEventDone(64)
				e.char.HP, e.char.MP = w.maxHPMP(e)
				rewards := w.countItem(e, 11899)
				reserve := w.residentProtectedGold(e) + w.residentTravelWorkingGold(e, activityPlanByID(t, id))
				var run *residentScriptRun
				packed, paid, landed, settled := false, false, false, false
				encounter := false
				used := 0
				for sec := 1; sec <= 3000; sec++ {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					floor, gold := e.floor, e.char.Gold
					meat := w.countItem(e, 1234)
					recovery := false
					if e.fight != nil {
						w.aiBattleCommands(e)
						// Count only an actual debit against a matching combat recovery order.
						if c := e.fight.cmd; c != nil && c.Kind == battle.UseItem && c.ItemFunc == "ITEM_useRecovery" {
							it := e.inv[c.ItemSlot]
							recovery = it != nil && it.ID == 1234
						}
						w.tryResolve(e.fight.room)
					} else {
						if now.Before(p.nextStep) {
							continue
						}
						p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
						w.stepAIResident(e)
						w.observeResidentWorkLedger(e)
					}
					if n := w.countItem(e, 1234); n != meat {
						if !settled || !recovery || meat-n != 1 {
							t.Errorf("unexplained ration change at %ds", sec)
							return
						}
						used++
					}
					if !packed && w.freeBagSlots(e) == 4 && w.countItem(e, 1234) == 2 {
						if residentSelectedBid(r.intent).Quest != id || paid {
							t.Error("packing outside original choice")
							return
						}
						packed = true
					}
					if e.char.Gold < reserve {
						t.Error("reserve violated")
						return
					}
					if gold != e.char.Gold && e.floor != r.circuit.gearShopFloor {
						if paid || !packed || gold-e.char.Gold != 7500 || w.residentQuestFeatherCount(e, "feather:3300") != 1 {
							t.Errorf("unexpected payment at %d", sec)
							return
						}
						paid = true
					}
					if r.script != nil && r.script.activityID == id {
						if run != nil && r.script != run {
							t.Error("restarted Shinku")
							return
						}
						run = r.script
					}
					if floor != e.floor && e.floor == 3300 {
						if !paid || landed || w.freeBagSlots(e) != 4 || w.countItem(e, 1234) != 2 {
							t.Error("wrong arrival")
							return
						}
						landed = true
					}
					if e.floor == 20301 && !encounter && e.fight == nil {
						encounter = true
						w.startBattleWith(e, []*battle.Fighter{{Slot: battle.EnemySlot(0), HP: 1, MaxHP: 1, Level: 1, Drops: []int{1235, 1236, 1237}}}, nil, nil)
						if e.fight == nil {
							t.Error("no encounter")
							return
						}
						e.fight.room.b.Surprised = -1
					}
					if encounter && !settled && e.fight == nil {
						if w.freeBagSlots(e) != 1 || w.countItem(e, 1235)+w.countItem(e, 1236)+w.countItem(e, 1237) != 3 {
							t.Error("wrong drop settlement")
							return
						}
						settled = true
					}
					if w.hasItem(e, 2706) {
						if !landed || !settled || run == nil || r.script != run || w.countItem(e, 2706) != 1 {
							t.Error("changed itinerary")
						}
						if w.countItem(e, 11899) != rewards || w.petAt(e, e.pets.Battle) != pet || e.inv[data.EquipSlots] != ticket || !w.hasItem(e, 2414) || w.countItem(e, 1234)+used != 2 {
							t.Errorf("changed protected assets rewardDiff=%d pet=%t ticket=%t shell=%t meat=%d", w.countItem(e, 11899)-rewards, w.petAt(e, e.pets.Battle) == pet, e.inv[data.EquipSlots] == ticket, w.hasItem(e, 2414), w.countItem(e, 1234))
						}
						t.Logf("collected at %ds, other net spend %d, combat rations %d", sec, 30000-e.char.Gold-7500, used)
						return
					}
				}
				t.Errorf("no Phoenix feather paid=%t packed=%t landed=%t flightStarted=%t settled=%t", paid, packed, landed, run != nil, settled)
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}
