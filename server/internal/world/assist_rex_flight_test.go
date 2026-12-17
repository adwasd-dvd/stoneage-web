package world

import (
	"fmt"
	"math/rand/v2"
	"sa/server/internal/proto"
	"testing"
	"time"
)

func TestRexFromGaruna(t *testing.T) {
	for _, ai := range []bool{false, true} {
		t.Run(fmt.Sprint(ai), func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "ore-mine", 5000, 45, 53)
			id := int(c.ID)
			cl := &fakeClient{}
			if !ai {
				w.Enter(c, cl)
			}
			w.Do(func() {
				e := w.players[id]
				if ai {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 5000, 45, 53)
					pet := w.petAt(e, e.pets.Battle)
					for pet.Level < 90 {
						if w.petGainExp(e, pet, g.Battle.NextLevelExp(pet.Level)) != 1 {
							t.Error("pet")
							return
						}
					}
					pet.HP = w.petMaxHP(pet)
				}
				w.Rules.EncounterRate = 0
				e.char.Level, e.char.Gold = 95, 50000
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
				rexSupplies(w, e)
				w.addItem(e.inv, w.newItem(g.Items[rexFeather]))
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				start := func(a proto.AssistScript) bool {
					if ai {
						w.chooseResidentIntent(e)
						b := residentSelectedBid(e.aiActor.resident.intent)
						if b.Quest != a.ID || !w.runResidentScoredAction(e, b) {
							t.Errorf("expected %s got %s %s %s", a.ID, b.Goal, b.Quest, b.Reason)
							return false
						}
					} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, ConfirmGold: true, GoldLimit: a.GoldBudget}); task == nil {
						t.Error(out)
						return false
					}
					return true
				}
				ore, _ := w.oreEntry(e, garunaBon)
				if !start(ore) {
					return
				}
				advanceOre(t, w, e, 0)
				if t.Failed() {
					return
				}
				checkOreResult(t, w, e, garunaBon)
				now = now.Add(4 * time.Minute)
				w.Rules.EncounterRate = 1
				w.rnd = rand.New(rand.NewPCG(1544, 1))
				a, p := w.rexEntry(e)
				if p != rexFlight || !sameIntSet(a.MaterialIDs, []int{13067, 2536, 2534, 2535, 2533}) {
					t.Errorf("flight at %d: %s %v", e.floor, a.Reason, a.MaterialIDs)
					return
				}
				if !start(a) {
					return
				}
				rexAdvance(t, w, e, rexAccept, 5106)
				if t.Failed() {
					return
				}
				if w.hasItem(e, rexFeather) || e.x != 20 || e.y != 36 {
					t.Error("landing")
				}
				if !ai {
					// No earlier reload may normalize the confirmation for us.
					rexAdvance(t, w, e, rexSwap, 0)
					if !w.hasItem(e, 2536) || !w.hasItem(e, 2534) || w.assistTaskCheckpoint(e, e.assistTask) == nil || !sameIntSet(a.MaterialIDs, []int{13067, 2536, 2534, 2535, 2533}) {
						t.Error("missing swap checkpoint or modified selection")
					}
					return
				}
				rexAdvance(t, w, e, 0, 0)
				rexEndCheck(t, w, e, 47000)
				checkOreResult(t, w, e, garunaBon)
			})
			if !ai && !t.Failed() && w.Panics() == 0 {
				<-w.Leave(id, cl)
				if !w.Flush(8 * time.Second) {
					t.Fatal("flush")
				}
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				cl = &fakeClient{}
				w.Enter(saved, cl)
				cp := waitAssistCheckpointOffer(t, w, cl)
				if cp == nil || cp.ID != rexID || cp.Step != int(rexSwap) {
					t.Fatalf("swap checkpoint %+v", cp)
				}
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
				exChar(w, id, func(e *entity) {
					if task := e.assistTask; task == nil || task.resumed == nil || task.rex != rexSwap || !sameIntSet(task.start.ConfirmItems, []int{2536, 2534, 2535, 2533}) || w.hasItem(e, rexFeather) {
						t.Error("swap resume")
						return
					}
					rexAdvance(t, w, e, 0, 0)
					rexEndCheck(t, w, e, 47000)
					checkOreResult(t, w, e, garunaBon)
				})
			}
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}

func TestRexFlightGuards(t *testing.T) {
	for _, change := range []string{"group", "cargo", "product", "progress", "reload"} {
		t.Run(change, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "danna-flight", 31205, 11, 11)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			exChar(w, id, func(e *entity) {
				e.char.Level = 95
				e.char.HP, e.char.MP = w.maxHPMP(e)
				add := func(id int) { w.addItem(e.inv, w.newItem(g.Items[id])) }
				add(2506)
				add(13047)
				if a, _ := w.rexEntry(e); a.Reason == "" {
					t.Error("group feather accepted")
				}
				add(13067)
				add(2414)
				a, _ := w.rexEntry(e)
				if a.Reason != "" || len(a.MaterialIDs) != 5 {
					t.Error(a.Reason)
					return
				}
				if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: rexID, ConfirmItems: []int{2536, 2534, 2535, 2533}}); task != nil {
					t.Error("missing ticket confirmation")
					return
				}
				task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: rexID, ConfirmItems: a.MaterialIDs})
				if task == nil {
					t.Error(out)
					return
				}
				if w.assistTaskCheckpoint(e, task) != nil {
					t.Error("saved unspent authorization")
				}
				slot, why := w.rexFlightSlot(e)
				if why != "" {
					t.Error(why)
					return
				}
				switch change {
				case "group":
					e.inv[slot] = nil
				case "cargo":
					add(2609)
				case "product":
					for i, it := range e.inv {
						if it != nil && it.ID == 2506 {
							e.inv[i] = nil
						}
					}
				case "progress":
					e.setEventNow(27)
				}
				w.stepRex(e, task)
				if change == "reload" {
					if task.rex != rexAccept || e.floor != 5106 || w.hasItem(e, 13067) || !w.hasItem(e, 13047) {
						t.Error("wrong flight")
					}
					return
				}
				if task.state != "stopped" || e.floor != 31205 || !w.hasItem(e, 13047) || !w.hasItem(e, 2414) || change != "group" && !w.hasItem(e, 13067) {
					t.Errorf("unsafe %s %s at %d", change, task.state, e.floor)
				}
			})
			if t.Failed() || change != "reload" {
				return
			}
			<-w.Leave(id, cl)
			if !w.Flush(8 * time.Second) {
				t.Fatal("flush")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			cl = &fakeClient{}
			w.Enter(saved, cl)
			cp := waitAssistCheckpointOffer(t, w, cl)
			if cp == nil || cp.ID != rexID || cp.Step != int(rexAccept) {
				t.Fatalf("checkpoint %+v", cp)
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
			exChar(w, id, func(e *entity) {
				task := e.assistTask
				if task == nil || task.resumed == nil || !sameIntSet(task.start.ConfirmItems, []int{2536, 2534, 2535, 2533}) || e.floor != 5106 || !w.hasItem(e, 13047) || !w.hasItem(e, 2506) || !w.hasItem(e, 2414) {
					t.Error("flight consent leaked or lost inventory")
				}
			})
		})
	}
}
