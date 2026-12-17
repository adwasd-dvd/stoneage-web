package world

import (
	"bytes"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/data"
)

func herbFixture(t *testing.T, w *World) *entity {
	t.Helper()
	e := arrivalHunter(t, w, arrivalTarget{floor: 1400, x: 74, y: 102})
	w.aiActors.nextTick = w.now().Add(time.Hour)
	if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
		t.Error(err)
		return nil
	}
	w.Rules.EncounterRate = 0
	e.char.Level, e.char.Gold = 15, 5000
	e.inv[data.SlotArm] = nil
	e.aiActor.resident.disposition.Style = "经商"
	e.char.HP, e.char.MP = w.maxHPMP(e)
	p := w.petAt(e, e.pets.Battle)
	p.TempNo, p.Skills[0] = 112, residentCraftSkill
	for _, id := range []int{11800, 11820} {
		w.addItem(e.inv, w.newItem(w.game.Items[id]))
	}
	return e
}

func TestWellAxeRecipe(t *testing.T) {
	if os.Getenv("STONEAGE_SCRIPT_TEST_DATA") == "" {
		t.Skip("requires scripts")
	}
	w, _, g := setup(t)
	w.Do(func() {
		e := herbFixture(t, w)
		p := w.residentCrafter(e)
		w.rnd = rand.New(rand.NewPCG(1968, 1))
		defs := []*data.ItemDef{g.Items[11800], g.Items[11820], g.Items[11950]}
		counts := map[int]int{}
		for i := 0; i < 200; i++ {
			e.lastMerge = 0
			counts[w.mergeItem(e, defs, p)]++
		}
		t.Log(counts)
		if counts[3003] == 0 || counts[11800]+counts[11820]+counts[11950] == 0 {
			t.Error("expected possible but uncertain result")
		}
	})
}

func TestWellAxeTrip(t *testing.T) {
	if os.Getenv("STONEAGE_SCRIPT_TEST_DATA") == "" {
		t.Skip("requires scripts")
	}
	w, _, _ := setup(t)
	w.Do(func() {
		e := herbFixture(t, w)
		r := e.aiActor.resident
		now := w.now()
		w.now = func() time.Time { return now }
		p, ok := w.wellCraftChoice(e)
		if !ok {
			t.Error("plan", p, w.wellCraftRoutesReady(), w.wellAxeOfferReady(e), w.residentSupplyWalkReady(e))
			return
		}
		w.stepAIResident(e)
		if r.sharedAssist == nil || !r.sharedAssist.wellCraft {
			t.Error("no trip", r.intent.Goal, e.aiActor.goal, w.rankResidentActions(e, w.residentDecisionState(e)))
			return
		}
		for i := 0; i < 3000 && r.sharedAssist != nil; i++ {
			now = now.Add(200 * time.Millisecond)
			e.stepTokens = 2
			if task := e.assistTask; task != nil {
				w.advanceAssistTask(e, task)
			}
			w.stepResidentSharedAssist(e)
		}
		if e.floor != 1400 || e.x != 79 || e.y != 73 || e.char.Gold != 4974 || r.craftExperience[residentCraftKey(wellAxe, 112)].Attempts != 1 {
			t.Error("end", e.floor, e.x, e.y, e.char.Gold, r.intent.Goal, r.craftExperience, residentScriptItemCounts(e))
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

// Interrupt before the free gate, in the cave, during shop handoff and
// immediately after payment. Each new world uses only the flushed save.
func TestWellAxeReload(t *testing.T) {
	for _, mode := range []string{"normal", "outboundChanged", "expired", "midExit", "rerank", "lostMaterial"} {
		t.Run(mode, func(t *testing.T) { checkWellAxeReload(t, mode) })
	}
}
func checkWellAxeReload(t *testing.T, mode string) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("requires scripts")
	}
	w, db, g := setup(t)
	w.Do(func() {
		e := herbFixture(t, w)
		w.aiActors.workLedger = residentLedgerOn
		w.observeResidentWorkLedger(e)
		e.aiActor.resident.intent = residentIntent{Goal: "train", Until: w.now().Add(-time.Second)}
		for range 2 {
			w.addItem(e.inv, w.newItem(g.Items[1235]))
		}
		if mode == "rerank" {
			w.placeOnFloor(e, 1400, 79, 73, 0)
			now := w.now()
			w.now = func() time.Time { return now }
			w.chooseResidentIntent(e)
			if e.aiActor.resident.intent.AfterCraft != "train" {
				t.Error("no prior training")
				return
			}
			now = now.Add(31 * time.Second)
			w.chooseResidentIntent(e)
			if e.aiActor.resident.intent.AfterCraft != "train" {
				t.Error("lost prior training")
				return
			}
			for i := 0; i < 100 && e.assistTask == nil; i++ {
				now = now.Add(1600 * time.Millisecond)
				e.stepTokens = 2
				w.stepAIResident(e)
			}
		} else {
			w.stepAIResident(e)
		}
		if e.assistTask == nil || e.assistTask.start.ID != wellRouteID {
			t.Error("departure")
			return
		}
		w.saveAIActor(e)
	})
	current := w
	for _, stage := range []string{"cave", "counter", "paid", "home", "saved"} {
		if t.Failed() || w.Panics() != 0 || !current.Flush(8*time.Second) {
			t.Fatal("save", stage)
		}
		n := New(g, db, w.log, 1)
		t.Cleanup(func() { n.Flush(8 * time.Second); close(n.saves) })
		if err := n.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		n.EnableAIResidentExpeditions()
		n.aiActors.workLedger = residentLedgerOn
		p := n.aiActors.profiles[aiCompanionProfiles]
		e := n.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
		if mode == "outboundChanged" && stage == "home" {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			path = filepath.Join(t.TempDir(), "changed.json")
			if err := os.WriteFile(path, bytes.ReplaceAll(raw, []byte(wellEntrance), []byte("s2-ffffffffffff")), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := n.LoadAIResidentScripts(path); err != nil {
			t.Fatal(err)
		}
		n.Rules.EncounterRate = 0
		now := n.now()
		n.now = func() time.Time { return now }
		r := p.resident
		if stage == "home" {
			switch mode {
			case "outboundChanged":
				if n.aiActors.scripts[wellRouteID] != nil || n.aiActors.scripts[wellReturnID] == nil {
					t.Fatal("independent return")
				}
			case "expired", "midExit":
				if mode == "midExit" && e.y < 35 {
					t.Fatal("not midway")
				}
				r.scriptCheckpoint.SavedAt = now.Add(-3 * time.Hour)
			case "lostMaterial":
				for i, it := range e.inv {
					if it != nil && it.ID == 11820 {
						e.inv[i] = nil
					}
				}
			}
		}
		if stage == "saved" {
			attempts := 1
			if mode == "expired" || mode == "midExit" || mode == "lostMaterial" {
				attempts = 0
				if !n.hasItem(e, 11950) {
					t.Fatal("lost herb")
				}
			}
			if attempts == 1 && r.intent.Goal != "train" {
				t.Fatal("training not resumed", r.intent.Goal, n.residentDecisionState(e))
			}
			if e.floor != 1400 || e.char.Gold != 4974 || r.craftExperience[residentCraftKey(wellAxe, 112)].Attempts != attempts || r.scriptCheckpoint != nil {
				t.Fatal("saved", e.floor, e.char.Gold, r.craftExperience)
			}
			return
		}
		cp := r.scriptCheckpoint
		n.stepAIResident(e)
		if r.sharedAssist == nil || !r.sharedAssist.wellCraft || e.assistTask == nil || e.assistTask.resumed != cp && !(stage == "home" && (mode == "expired" || mode == "midExit")) {
			t.Fatal(stage, "resume", cp, e.floor, e.x, e.y, e.char.Gold, r.intent.Goal, n.aiActors.scriptResume)
		}
		reached := false
		for i := 0; i < 3000 && r.sharedAssist != nil; i++ {
			now = now.Add(200 * time.Millisecond)
			e.stepTokens = 2
			if task := e.assistTask; task != nil {
				n.advanceAssistTask(e, task)
			}
			if stage == "cave" && e.floor == 10402 || stage == "counter" && r.sharedAssist.task.state == "done" {
				reached = true
				break
			}
			n.stepResidentSharedAssist(e)
			n.observeResidentWorkLedger(e)
			if r.workLedger == nil || r.workLedger.current.Key != "" || now.Before(r.nextScriptTrial) {
				t.Fatal("procurement replaced resident work", stage, r.nextScriptTrial)
			}
			if stage == "paid" && r.sharedAssist != nil && r.sharedAssist.id == wellReturnID && (mode != "midExit" || e.y >= 35) || stage == "home" && r.sharedAssist == nil && e.floor == 1400 {
				reached = true
				break
			}
		}
		want := 5000
		if stage == "paid" || stage == "home" {
			want -= 26
		}
		if stage == "paid" && (n.countItem(e, 11950) != 1 || len(r.craftExperience) != 0) {
			t.Fatal("purchase before return")
		}
		if !reached || e.char.Gold != want {
			t.Fatal(stage, "landing", e.floor, e.x, e.y, e.char.Gold, r.intent.Goal, r.craftExperience)
		}
		n.saveAIActor(e)
		current = n
	}
}

func TestWellAxeGuards(t *testing.T) {
	if os.Getenv("STONEAGE_SCRIPT_TEST_DATA") == "" {
		t.Skip("requires scripts")
	}
	for _, mode := range []string{"weapon", "skill", "quest", "gold", "full", "price", "expired", "cancelled", "owned", "guide", "stone"} {
		t.Run(mode, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				e := herbFixture(t, w)
				r := e.aiActor.resident
				if mode == "guide" {
					if msg := w.assignResidentScript(e, wellRouteID); e.assistTask == nil {
						t.Error(msg)
						return
					}
				} else {
					w.stepAIResident(e)
					if r.sharedAssist == nil || !r.sharedAssist.wellCraft {
						t.Error("no trip")
						return
					}
				}
				now := w.now()
				w.now = func() time.Time { return now }
				for i := 0; i < 3000 && e.assistTask != nil; i++ {
					now = now.Add(200 * time.Millisecond)
					e.stepTokens = 2
					w.advanceAssistTask(e, e.assistTask)
				}
				if e.floor != 10408 || r.sharedAssist == nil || r.sharedAssist.task.state != "done" {
					t.Error("counter")
					return
				}
				add := func(id int) int { return w.addItem(e.inv, w.newItem(g.Items[id])) }
				switch mode {
				case "weapon":
					add(3003)
				case "skill":
					w.residentCrafter(e).Skills[0] = -1
				case "quest":
					for _, it := range e.inv {
						if it != nil && it.ID == 11800 {
							it.QuestReward = true
						}
					}
				case "gold":
					e.char.Gold = w.residentProtectedGold(e) + 25
				case "full":
					for w.freeBagSlots(e) > 0 {
						if add(3000) < 0 {
							break
						}
					}
				case "price":
					n := w.wellOffer(e).shop
					old := n.npc
					cp := *old
					cp.Arg = "buy_rate:2|" + cp.Arg
					n.npc = &cp
					defer func() { n.npc = old }()
					if w.wellAxeOfferReady(e) {
						t.Error("price did not change")
						return
					}
				case "expired":
					r.intent.Until = now
				case "cancelled":
					r.intent.Goal = "explore"
				case "owned":
					add(11950)
				case "stone":
					add(2575)
				}
				gold := e.char.Gold
				w.stepResidentSharedAssist(e)
				want := 0
				if mode == "owned" {
					for i := 0; i < 500 && r.sharedAssist != nil; i++ {
						now = now.Add(200 * time.Millisecond)
						e.stepTokens = 2
						w.advanceAssistTask(e, e.assistTask)
						w.stepResidentSharedAssist(e)
					}
					want = 1
				}
				if e.char.Gold != gold || r.craftExperience[residentCraftKey(wellAxe, 112)].Attempts != want || want == 0 && (!w.hasItem(e, 11800) || !w.hasItem(e, 11820) || w.hasItem(e, 11950)) {
					t.Error("unexpected transaction", e.char.Gold, r.craftExperience)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}
