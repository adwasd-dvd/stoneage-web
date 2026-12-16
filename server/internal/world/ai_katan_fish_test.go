package world

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestKatanFishResident(t *testing.T) {
	lib := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if lib == "" {
		t.Skip("requires imported scripts")
	}
	for _, tc := range []struct {
		floor, x, y, temp int
		second            bool
	}{
		{3400, 63, 48, 224, false}, {3400, 63, 48, 221, true}, {1100, 48, 95, 223, false}, {1000, 92, 99, 222, true},
	} {
		t.Run(testWorldGame(t).Battle.Temps[tc.temp].Name, func(t *testing.T) {
			g := testWorldGame(t)
			db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "fish.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			w := New(g, db, slog.Default(), 1)
			defer close(w.saves)
			defer w.Flush(8 * time.Second)
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			if _, err := w.LoadAIResidentScripts(lib); err != nil {
				t.Fatal(err)
			}
			w.EnableAIResidentExpeditions()
			w.aiActors.adaptiveTraining = true
			w.Rules.EncounterRate = 1
			w.rnd = rand.New(rand.NewPCG(88, uint64(tc.temp)))
			a := w.aiActors.profiles[aiCompanionProfiles]
			e := w.placeAIActor(a, tc.floor, tc.x, tc.y)
			prepareSharedAssistResident(w, e)
			e.noenemy = 0 // Allow native encounters throughout the walk.
			e.char.Level, e.char.Charm, e.char.Gold = 80, 90, 100000
			e.char.Str, e.char.Vital, e.char.Dex, e.char.Tgh = 25, 70, 90, 60
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.pets.Pets[0] = nil
			e.pets.Pets[1] = nil
			e.setEventNow(35)
			if tc.second {
				ring := w.newItem(g.Items[2607])
				slot := data.EquipSlot(g.Items[2607].Type)
				if slot < 0 {
					t.Fatal("missing ring")
				}
				e.inv[slot] = ring
				if !residentReservesQuestItem(e, 2607) || !w.packResidentQuestEquipment(e) || !w.exItemCheck(e, 2607, exEq) {
					t.Fatal("equipped receipt was not packed")
				}
			}
			if tc.floor == 3400 && tc.second {
				w.addItem(e.inv, w.newItem(g.Items[13066]))
			}
			now := w.now()
			w.now = func() time.Time { return now }
			r := a.resident
			p, score := w.residentScriptOffer(e, w.residentDecisionState(e))
			if p == nil {
				t.Fatal("no offer")
			}
			k := w.katanTarget(e, p)
			if k == nil || k.temp != tc.temp || score <= 0 {
				t.Fatalf("choice=%s score=%v", p.ID, score)
			}
			// A name alone is not a match. Conversely a renamed match in
			// storage or the active slot must suppress duplicate hunting.
			e.pets.Pets[2] = &Pet{TempNo: tc.temp, Owner: e.char.ID, Level: 25, HP: 10}
			if !w.residentPetSaleProtected(e, 2) || w.residentFusionSpare(e, 2) {
				t.Fatal("eligible fish offered for disposal")
			}
			e.pets.Pets[2].Level = 26
			if w.residentPetSaleProtected(e, 2) || w.katanTarget(e, p) == nil {
				t.Fatal("overlevel fish is not accepted by Katan")
			}
			e.pets.Pets[2] = nil
			spare := &Pet{TempNo: tc.temp, Level: 25, FreeName: "留用"}
			e.pets.Pool = append(e.pets.Pool, spare)
			if w.katanTarget(e, p) != nil {
				t.Error("stored target ignored")
			}
			spare.EventPet = true
			if w.katanTarget(e, p) == nil {
				t.Error("event pet cannot fulfill ordinary PET=25")
			}
			spare.EventPet = false
			e.pets.Pool = e.pets.Pool[:len(e.pets.Pool)-1]
			e.pets.Pets[0] = spare
			if w.katanTarget(e, p) != nil {
				t.Error("renamed target ignored")
			}
			spare.TempNo, spare.FreeName = 171, k.pet
			if w.katanTarget(e, p) == nil {
				t.Error("unrelated name suppressed hunt")
			}
			e.pets.Pets[0] = nil
			var selected residentBid
			for _, bid := range w.rankResidentActions(e, w.residentDecisionState(e)) {
				if bid.Goal == "script" && bid.Script == p.ID {
					selected = bid
					break
				}
			}
			if selected.Script == "" {
				t.Fatal("fish not eligible in normal ranking")
			}
			if !w.runResidentScoredAction(e, selected) {
				t.Fatal("refused scored action")
			}
			if tc.floor == 3400 && !tc.second {
				if p.ID != airlineFishPrepared || r.sharedAssist == nil {
					t.Fatalf("missing preparation %s", p.ID)
				}
				runResidentSupply(t, w, e)
				now = w.now()
				w.now = func() time.Time { return now }
				for range 30 {
					if r.afterSupply == nil {
						break
					}
					now = now.Add(500 * time.Millisecond)
					e.stepTokens = StepBurst
					w.stepAIResident(e)
				}
				if w.countItem(e, 13066) != 1 || e.char.Gold != 98000 {
					t.Fatalf("supply %d %d", w.countItem(e, 13066), e.char.Gold)
				}
			}
			if r.script == nil {
				t.Fatalf("did not start %s goal=%s why=%s", p.ID, a.goal, w.arrivalTargetDeparture(e, k.arrivalTarget))
			}
			run := r.script
			travel := 0
			if residentScriptCheckpointable(run) {
				t.Error("an old selection must not authorize a later catch")
			}
			checked := false
			for range 4000 {
				if r.script == nil && e.fight == nil {
					break
				}
				now = now.Add(500 * time.Millisecond)
				e.stepTokens = StepBurst
				if e.fight != nil {
					ft := e.fight
					if run.arrival == nil && ft.b.Turn == 0 {
						travel++
					}
					if !checked && run.arrival != nil {
						checked = true
						if !w.katanHuntValid(e, run) {
							t.Error("valid arrival rejected")
						}
						e.pets.Pool = append(e.pets.Pool, &Pet{TempNo: k.temp, Level: 25})
						if w.katanHuntValid(e, run) {
							t.Error("duplicate allowed in combat")
						}
						e.pets.Pool = e.pets.Pool[:len(e.pets.Pool)-1]
						if !tc.second {
							inv := e.inv
							backup := *inv
							e.inv = &backup
							w.addItem(e.inv, w.newItem(g.Items[2607]))
							if w.katanHuntValid(e, run) {
								t.Error("continued outdated pair")
							}
							e.inv = inv
						}
					}
					w.aiBattleCommands(e)
					if ft.cmd != nil && ft.cmd.Kind == battle.Capture && (!k.matches(ft.cmd.CaptureOnly) || ft.cmd.CaptureOnly != ft.b.F[ft.cmd.Target]) {
						t.Fatal("unlocked capture")
					}
					w.resolveTurn(ft.room)
				} else {
					w.stepAIResident(e)
				}
			}
			t.Log("travel battles", travel, p.ID, e.floor, e.x, e.y, run.huntBattles, run.huntSightings, run.huntAttempts, run.huntCaught, a.goal)
			if !checked || r.script != nil || !run.huntCaught || run.huntAttempts < 1 || e.pets.freeCount() != PetSlots-1 || w.katanTarget(e, p) != nil {
				t.Fatalf("catch failed, remaining slots %d", e.pets.freeCount())
			}
			if !w.Flush(8 * time.Second) {
				t.Fatal("flush")
			}
			next := New(g, db, slog.Default(), 1)
			defer close(next.saves)
			defer func() {
				if !next.Flush(8 * time.Second) {
					t.Error("reload flush")
				}
			}()
			if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			a = next.aiActors.profiles[aiCompanionProfiles]
			e = next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
			if !e.eventNow(35) || next.hasItem(e, 2607) != tc.second {
				t.Error("lost stage")
			}
			for _, pet := range e.pets.Pets {
				if pet != nil && pet.TempNo == tc.temp && pet.GetLevel >= k.low && pet.GetLevel <= k.high {
					// A newly captured fish often fills slot zero, which has its own
					// protection. Verify the quest guard in an ordinary slot too.
					probe, roster := *e, *e.pets
					probe.pets = &roster
					roster.Pets[2] = pet
					if !next.residentPetSaleProtected(&probe, 2) || next.residentFusionSpare(&probe, 2) {
						t.Error("lost protection on reload")
					}
					t.Log("reloaded", pet.Name, pet.Level)
					return
				}
			}
			t.Error("missing catch")
		})
	}
}

func TestKatanFishRequest(t *testing.T) {
	lib := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if lib == "" {
		t.Skip("requires imported scripts")
	}
	w, _, _ := setup(t)
	n := findNPC(t, w, "ExChangeMan", "seimu/event/event02_1")
	w.Do(func() {
		e := contractTestResident(t, w, 100, n.x+1, n.y)
		prepareSharedAssistResident(w, e)
		// Start several steps away, as the NPC may spawn anywhere in the strip.
		for _, d := range MOVE {
			x, y := n.x+4*d[0], n.y+4*d[1]
			if w.game.Tiles.Walkable(w.game.Floors[100], x, y) && !npcStandsAt(w, 100, x, y) {
				w.placeOnFloor(e, 100, x, y, 2)
				if w.residentScriptStartDistance(e, aiWaypoint{x: n.x, y: n.y, radius: 1}) >= 0 {
					break
				}
			}
		}
		if max(abs(e.x-n.x), abs(e.y-n.y)) <= 1 {
			t.Error("not testing approach")
			return
		}
		e.char.Level, e.char.Charm = 80, 90
		w.aiActors.adaptiveTraining = true
		w.Rules.EncounterRate = 1
		if _, err := w.LoadAIResidentScripts(lib); err != nil {
			t.Error(err)
			return
		}
		if w.katanRequest(e) != n {
			t.Error("no request")
			return
		}
		ranking := w.rankResidentActions(e, w.residentDecisionState(e))
		for _, bid := range ranking {
			if bid.Quest != katanFishQuest {
				continue
			}
			now, clock := w.now(), w.now
			w.now = func() time.Time { return now }
			defer func() { w.now = clock }()
			for range 40 {
				if e.eventNow(35) {
					break
				}
				now = now.Add(500 * time.Millisecond)
				e.stepTokens = StepBurst
				if !w.runResidentScoredAction(e, bid) {
					break
				}
			}
			if !e.eventNow(35) || e.window != nil || e.residentNPC != nil || w.stepKatanRequest(e) || !e.eventNow(35) {
				t.Error("did not accept exactly once")
			}
			return
		}
		t.Errorf("no bid, top=%s %s", ranking[0].Goal, ranking[0].Quest)
	})
}
