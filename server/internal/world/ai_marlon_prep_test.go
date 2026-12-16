package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/battle"
)

func TestMarlonPreparation(t *testing.T) {
	for _, mode := range []string{"full", "one", "two", "samu", "held", "group", "freed", "two-bag", "stacked", "blocked-counter", "shop-exit", "second-exit", "blocked-shop", "blocked-start", "blocked-landing", "blocked-hunt", "short", "pool", "standby", "swapped", "second-short", "timeout", "microphone", "wares"} {
		t.Run(mode, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.Rules.EncounterRate = 1
				now := w.now()
				w.now = func() time.Time { return now }
				a := w.aiActors.profiles[aiCompanionProfiles]
				c := &fishingCircuit
				if mode == "samu" {
					c = &samugirCircuit
				}
				x, y := 65, 58
				if c == &samugirCircuit {
					x, y = 86, 98
				}
				e := w.placeAIActor(a, c.villageFloor, x, y)
				r := a.resident
				r.circuit = c
				e.char.Level, e.char.Charm, e.char.Gold = 90, 100, 50000
				e.char.Vital, e.char.Tgh, e.char.Str, e.char.Dex = 65, 50, 20, 45
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.pets.Pets[0] = petFromFighter(enemyFighter(w, g.Battle.Enemies[307], 65, battle.EnemySlot(0)), e.char.ID)
				e.pets.Pets[0].HP = w.petMaxHP(e.pets.Pets[0])
				e.pets.Pets[0].VariableAI = 10000
				e.pets.Battle, e.pets.Ride = 0, -1
				need := 2
				if mode == "one" {
					need = 1
				}
				if mode == "blocked-hunt" {
					w.addItem(e.inv, w.newItem(g.Items[2456]))
				}
				if mode == "two" {
					need = 0
				}
				fillMarlonRoster(w, e, need)
				fee := petPoolCost(e)
				ticket := 7500
				if mode == "group" {
					w.addItem(e.inv, w.newItem(g.Items[13046]))
					ticket = 0
				}
				if mode == "held" {
					w.addItem(e.inv, w.newItem(g.Items[13066]))
					ticket = 0
				}
				if mode == "two-bag" || mode == "stacked" {
					for w.freeBagSlots(e) > 2 {
						w.addItem(e.inv, w.newItem(g.Items[1959]))
					}
					if mode == "stacked" {
						it := w.newItem(g.Items[13066])
						it.Pile = 2
						w.addItem(e.inv, it)
						if w.beginMarlonDeparture(e) {
							t.Error("counted stacked feather as an empty slot")
						}
						return
					}
				}
				q, ok := w.planMarlonDeparture(e)
				if !ok || q.offer.good.price != ticket {
					t.Errorf("not ready %d quote %d atk %d", e.floor, q.offer.good.price, w.stats(e).Atk)
					return
				}
				if q.offer.shop != nil {
					for i, good := range w.buyerShopGoods(e, q.offer.shop) {
						if good == q.offer.good {
							t.Logf("floor %d, ticket %d at shop position %d", e.floor, good.def.ID, i+1)
						}
					}
				}
				switch mode {
				case "blocked-start":
					e.x, e.y = 77, 57
				case "pool":
					e.pets.Pool = make([]*Pet, poolLimit(e)-1)
				case "short":
					e.char.Gold = w.residentProtectedGold(e) + need*fee + ticket - 1
				case "wares":
					w.addItem(e.inv, w.newItem(g.Items[1528]))
				case "microphone":
					w.addItem(e.inv, w.newItem(g.Items[2609]))
				}
				gold, roster := e.char.Gold, e.pets.Pets
				if mode == "blocked-start" || mode == "pool" || mode == "short" || mode == "wares" || mode == "microphone" {
					if w.beginMarlonDeparture(e) || e.char.Gold != gold || e.pets.Pets != roster {
						t.Error("started despite gap")
					}
					return
				}
				if !w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: marlonQuest}) {
					t.Error("start failed")
					return
				}
				for i := 0; i < 600 && r.marlonPrep != nil; i++ {
					now = now.Add(1600 * time.Millisecond)
					e.stepTokens = 2
					if e.floor == c.petShopFloor && (mode == "shop-exit" || mode == "second-exit" && len(e.pets.Pool) == 1) {
						def := g.Items[2844]
						door := c.leavePetShop[r.doorOffset]
						if !w.blockedByGround(e.floor, door.x, door.y) {
							w.putGround(e.floor, door.x, door.y, "item", def.Name, def.Image, &ground{item: w.newItem(def)})
						}
					}
					if (mode == "blocked-landing" || mode == "blocked-hunt") && w.hasItem(e, 13046) ||
						mode == "blocked-counter" && e.floor == c.petShopFloor ||
						mode == "blocked-shop" && len(e.pets.Pool) == 2 && e.floor == c.villageFloor {
						def := g.Items[2844]
						door := marlonFirstDoor(mode == "blocked-hunt")
						if !w.blockedByGround(3400, door.x, door.y) {
							w.putGround(3400, door.x, door.y, "item", def.Name, def.Image, &ground{item: w.newItem(def)})
						}
					}
					if mode == "freed" && e.floor == c.petShopFloor && need > 0 {
						// Another activity already made room before reaching the clerk.
						e.pets.Pets[3], e.pets.Pets[4] = nil, nil
						need = 0
					}
					if len(e.pets.Pool) == 1 {
						if mode == "timeout" {
							now = now.Add(4 * time.Minute)
						}
						if mode == "second-short" {
							e.char.Gold = w.residentProtectedGold(e) + fee + ticket - 1
							gold = e.char.Gold + fee
						}
						if mode == "standby" {
							e.pets.Standby |= 1 << 4
						}
						if mode == "swapped" {
							p := *roster[4]
							e.pets.Pets[4] = &p
						}
					}
					w.stepAIResident(e)
				}
				if mode == "blocked-counter" || mode == "blocked-shop" || mode == "shop-exit" || mode == "second-exit" {
					n := 0
					if mode == "second-exit" {
						n = 1
					}
					if mode == "blocked-shop" {
						n = 2
					}
					if r.marlon != nil || r.marlonPrep != nil || e.char.Gold != gold-n*fee || !slices.Equal(e.pets.Pool, roster[3:3+n]) || !slices.Equal(e.pets.Pets[3+n:], roster[3+n:]) || w.hasItem(e, 13046) {
						t.Errorf("blocked door caused spending: %s", a.goal)
					}
					return
				}
				if mode == "blocked-landing" || mode == "blocked-hunt" {
					if r.marlon != nil || r.marlonPrep != nil || e.floor != c.villageFloor || !w.hasItem(e, 13046) || e.char.Gold != gold-need*fee-ticket {
						t.Errorf("blocked landing spent ticket or did not stop: %s", a.goal)
					}
					return
				}
				if mode == "standby" || mode == "swapped" || mode == "second-short" || mode == "timeout" {
					if r.marlonPrep != nil || r.marlon != nil || e.char.Gold != gold-fee || len(e.pets.Pool) != 1 || e.pets.Pool[0] != roster[3] || e.pets.Pets[4] == nil {
						t.Errorf("second deposit not stopped %s", a.goal)
					}
					return
				}
				if e.floor != 3400 || r.marlon == nil || r.marlonPrep != nil || e.char.Gold != gold-need*fee-ticket || !slices.Equal(e.pets.Pool, roster[3:3+need]) || e.pets.freeCount() != 2 || w.hasItem(e, 13046) || w.hasItem(e, 13066) {
					t.Errorf("floor=%d at %d %d spent=%d stored=%d goal=%s", e.floor, e.x, e.y, gold-e.char.Gold, len(e.pets.Pool), a.goal)
				}
			})
		})
	}
}

func fillMarlonRoster(w *World, e *entity, need int) {
	e.pets.Standby = 6
	for i := 1; i < 3+need; i++ {
		p := w.petFromEnemy(w.game.Battle.Enemies[95])
		p.Owner, p.Level, p.HP = e.char.ID, i, 20
		p.TempNo, p.Rare, p.LimitLevel = 95, 0, 0
		e.pets.Pets[i] = p
	}
}
