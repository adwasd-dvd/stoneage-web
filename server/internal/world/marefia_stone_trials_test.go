package world

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// Trials B and C start at the named site. The actor does not travel or
// earn the initial loadout. Only the dedicated career test covers those.
func runStoneTrial(t *testing.T, g *data.Game, seed uint64, floor, x, y int, run func(*testing.T, *World, *entity, *Pet)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		db, err := store.OpenSQLite(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		w := New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
		defer close(w.saves)
		defer close(w.fam.saves)
		start := time.Now()
		w.now = func() time.Time { return time.Unix(1800000000, 0).UTC().Add(time.Since(start)) }
		w.started = w.now()
		// New built the buses on synctest's epoch. Rebase their clocks too:
		// otherwise the whole fleet is overdue at t=0. Phase transport one
		// nanosecond after actors to break select ties on the shared RNG
		// (route selection vs. combat). Keep all native loop intervals.
		for _, n := range w.buses {
			b := n.bus
			b.at = w.started.Add(time.Nanosecond)
			b.lastLoop, b.nextLoop = b.at, b.at.Add(w.busInterval(b))
		}
		w.Rules.ExpRate, w.Rules.BattleGold = 3, 100
		if w.Rules.EncounterRate != 1 || w.Rules.DropRate != 1 {
			t.Fatal("unexpected encounter or drop rate")
		}
		w.rnd = rand.New(rand.NewPCG(2570, seed))
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		a := w.aiActors.profiles[aiCompanionProfiles]
		a.char.Level = 140
		e := w.placeAIActor(a, floor, x, y)
		// Isolate the assigned activity while retaining normal battle ticks.
		a.nextStep = w.now().Add(24 * time.Hour)
		e.inv = &inventory{}
		e.inv[9] = w.newItem(g.Items[19624])
		e.pets = parsePets("")
		m := w.petFromEnemy(g.Battle.Enemies[1479])
		m.Level, m.LimitLevel, m.Owner = 70, 70, e.char.ID
		m.Alloc = [4]int{27, 23, 23, 27}
		if seed%2 == 0 {
			m.Alloc = [4]int{24, 23, 27, 26}
		}
		w.addPet(e, m)
		e.pets.Battle = -1
		for _, flag := range []int{4, 69, 70} {
			e.setEventDone(flag)
		}
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 600, 600, 600, 300
		e.char.HP, e.char.MP = w.maxHPMP(e)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); w.Run(ctx) }()
		defer func() { cancel(); <-done }()
		run(t, w, e, m)
		if w.Panics() != 0 || w.now().Sub(w.started) != time.Since(start) {
			t.Fatal("world panic or clock drift")
		}
	})
}

// Eight paired streams, each covering every color. Count carriers and
// rolled drops separately from actual acquisitions, including zero yields.
func TestMarefiaStoneYield(t *testing.T) {
	g := testWorldGame(t)
	for seed := uint64(1); seed <= 8; seed++ {
		for _, h := range MarefiaStoneReferences() {
			t.Run(fmt.Sprintf("%d/%s", seed, h.Script), func(t *testing.T) {
				runStoneTrial(t, g, seed, h.Floor, h.X, h.Y, func(t *testing.T, w *World, e *entity, m *Pet) {
					var next time.Time
					var battles, carriers, rolls, deaths, won, escaped, eligible, assigned, previous int
					client := &fakeClient{}
					w.Do(func() {
						// The battle service chooses again on entry. Isolate the hunter
						// by parking its MM with the standard standby setting.
						slot, _, _ := journeyPet(e)
						e.pets.Standby |= 1 << slot
						e.client = client
					})
					var last *fight
					gold, before := e.char.Gold, m.Alloc
					for sec := 1; sec <= 1800; sec++ {
						time.Sleep(time.Second)
						synctest.Wait()
						finished := false
						w.Do(func() {
							if last != nil && e.fight == nil {
								end, ok := find[*proto.BattleEnd](client.take())
								if !ok {
									t.Error("battle settled without a result")
									finished = true
									return
								}
								if end.Result == "win" {
									won++
									eligible += rolls - previous
									for _, item := range last.b.F[last.slot].Loot {
										if item == h.Item {
											assigned++
										}
									}
								} else if end.Result == "escape" {
									escaped++
								}
								if last.b.F[last.slot].HP <= 0 {
									deaths++
								}
								last = nil
							}
							if e.fight != nil {
								return
							}
							if deaths > 0 || e.floor != h.Floor || sec > 1200 || w.freeBagSlots(e) < 3 {
								finished = true
								return
							}
							w.assistStationary(e, &next)
							if ft := e.fight; ft != nil {
								if w.petAt(e, ft.pet) == m {
									t.Error("parked MM entered combat")
									finished = true
									return
								}
								last = ft
								previous = rolls
								battles++
								for _, f := range ft.b.F {
									if f == nil || !f.Enemy() || f.Seed == nil || f.Seed.EnemyID != h.Enemy {
										continue
									}
									carriers++
									for _, id := range f.Drops {
										if id == h.Item {
											rolls++
										}
									}
								}
							}
						})
						if !finished {
							continue
						}
						got := w.countItem(e, h.Item)
						t.Logf("MM-B seed=%d stone=%d s=%d battles=%d wins=%d escapes=%d carriers=%d rolled=%d win_rolls=%d assigned=%d acquired=%d gold_cost=%d feathers=0 deaths=%d growth=%v", seed, h.Item, sec, battles, won, escaped, carriers, rolls, eligible, assigned, got, gold-e.char.Gold, deaths, stoneTrialGrowth(before, m.Alloc))
						if battles == 0 || got != assigned || assigned > eligible || eligible > rolls || rolls > carriers || !w.hasItem(e, 19624) || m.Alloc != before {
							t.Error("stone trial accounting")
						}
						return
					}
					t.Error("battle did not settle")
				})
			})
		}
	}
}

func stoneTrialGrowth(before, after [4]int) [4]int {
	for i := range after {
		after[i] -= before[i]
	}
	return after
}
