package world

import (
	"maps"
	"math/rand/v2"
	"testing"
	"time"
)

func TestMiningAtCapacity(t *testing.T) {
	for _, mode := range []string{"ordinary", "reward", "different argument", "assigned", "nonstackable", "expires at logout"} {
		t.Run(mode, func(t *testing.T) {
			game := *testWorldGame(t)
			if mode == "nonstackable" || mode == "expires at logout" {
				game.Items = maps.Clone(game.Items)
				meat := *game.Items[1238]
				meat.CanPile = mode != "nonstackable"
				meat.DropAtLogout = mode == "expires at logout"
				game.Items[meat.ID] = &meat
			}
			w, _, _ := setupWithGame(t, &game)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				now := w.now()
				w.now = func() time.Time { return now }
				w.EnableAIResidentExpeditions()
				w.EnableResidentPacing()
				w.aiActors.workLedger = residentLedgerOn
				w.aiActors.nextTick = now.Add(time.Hour)
				w.rnd = rand.New(rand.NewPCG(61, 13))
				w.Rules.EncounterRate, w.Rules.DropRate = 3, 100
				p := w.aiActors.profiles[aiCompanionProfiles]
				e := w.placeAIActor(p, 10603, 41, 24)
				miningSpaceFixture(e)
				e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 600, 950, 500, 400
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.pets.Battle = -1
				e.inv = &inventory{}
				w.addItem(e.inv, w.newItem(game.Items[2477]))
				// Six singles make four spaces. The fifth needs two legal
				// transfers into separate stacks of the same plain ration.
				for range 6 {
					w.addItem(e.inv, w.newItem(game.Items[1234]))
				}
				var piles [3]*Item
				for i := range piles {
					piles[i] = w.newItem(game.Items[1238])
					piles[i].Pile = 2
					w.addItem(e.inv, piles[i])
				}
				switch mode {
				case "reward":
					piles[1].QuestReward = true
				case "assigned":
					piles[0].AngelMissionID = 1
				case "different argument":
					piles[2].Arg = "体1"
				}
				for w.freeBagSlots(e) > 0 {
					w.addItem(e.inv, w.newItem(game.Items[2469]))
				}
				if w.inventoryPileLimit(e) != 3 {
					t.Error("expected a three-unit pile limit")
					return
				}
				filler, pool := w.countItem(e, 2469), e.char.Pool
				if before := e.inv.String(); w.stackResidentPiles(e, 5, 1238) || e.inv.String() != before {
					t.Error("unrelated bag cleanup divided a partial stack")
					return
				}
				w.startResidentScript(e, &residentHeroWaterStoneScript)
				run := p.resident.script
				w.stepAIResident(e)
				_, store := w.residentSamugirStore(e)
				if p.resident.review == "" || w.freeBagSlots(e) != 0 || w.stepResidentBagBuffer(e) || store > 0 {
					t.Error("expected a mining block without access to village storage")
					return
				}
				started := false
				for tick := range 180 {
					now = now.Add(time.Second)
					if mode == "ordinary" && (tick%10 == 0 || p.resident.script != run) {
						t.Logf("tick=%d script=%t floor=%d fight=%t goal=%s hp=%d food=%d/%d book=%d filler=%d death=%d", tick, p.resident.script == run, e.floor, e.fight != nil, p.goal, e.char.HP, w.countItem(e, 1234), w.countItem(e, 1238), w.countItem(e, 2477), w.countItem(e, 2469), run.deaths)
						if p.resident.script != run {
							break
						}
					}
					if fight := e.fight; fight != nil {
						if mode != "ordinary" || fight.room.practiceArea == nil || fight.room.practiceArea.Index != heroMiningEncounter {
							t.Error("unexpected fight")
							return
						}
						if !started {
							if e.char.Gold != 10000 || w.freeBagSlots(e) != 5 || e.char.Items != e.inv.String() {
								t.Error("first fight did not begin with five saved empty slots at zero cost")
								return
							}
							started = true
						}
						w.aiBattleCommands(e)
						w.tryResolve(fight.room)
						if w.countItem(e, heroMiningOre) > 0 {
							break
						}
					} else if !now.Before(p.nextStep) {
						w.stepAIResident(e)
					}
				}
				free, ore := w.freeBagSlots(e), w.countItem(e, heroMiningOre)
				t.Logf("free=%d ore=%d gold=%d", free, ore, e.char.Gold)
				if p.resident.script != run || run.pc != 0 || e.char.Pool != pool || w.countItem(e, 2477) != 1 ||
					w.countItem(e, 1234) != 6 || w.countItem(e, 1238) != 6 || w.countItem(e, 2469) != filler {
					t.Error("changed the original run or lost inventory")
				}
				if mode == "ordinary" {
					if !started || ore == 0 || free+ore != 5 || piles[0].Pile != 3 || piles[1].Pile != 3 {
						t.Error("did not resume mining with five slots")
					}
				} else if free != 4 || ore != 0 || e.char.Gold != 10000 || piles[0].Pile != 2 || piles[1].Pile != 2 || piles[2].Pile != 2 {
					t.Error("partially rearranged incompatible supplies or started mining too soon")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
