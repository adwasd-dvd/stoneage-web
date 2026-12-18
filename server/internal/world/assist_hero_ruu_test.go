package world

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestHeroWaterStoneStartsAtMarinaAndReturnsBothDispatches(t *testing.T) {
	for _, resident := range []bool{false, true} {
		t.Run(fmt.Sprintf("resident=%t", resident), func(t *testing.T) {
			w, db, game := setup(t)
			const floor, x, y = 5530, 31, 7
			var e *entity
			if !resident {
				c := newChar(t, db, "hero-marina-to-titan", floor, x, y)
				w.Enter(c, &fakeClient{})
				exChar(w, int(c.ID), func(player *entity) { e = player })
			}
			w.Do(func() {
				w.Rules.EncounterRate = 0
				if resident {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], floor, x, y)
					// The start check counts the quest's native purchases (#660).
					e.char.Gold = 50000
				}
				e.char.Level = 80
				e.setEventDone(4)
				e.setEventDone(63)
				w.addItem(e.inv, w.newItem(game.Items[2414]))
			})
			if t.Failed() {
				return
			}
			if !resident {
				w.AssistTaskControl(e.id, proto.AssistTaskControl{ID: "quest:hero-water-stone", Action: "start",
					ConfirmPet: true, ConfirmItems: []int{2471, 2474}})
			}
			w.Do(func() {
				now, clock := w.now(), w.now
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				if resident && !w.startResidentActivityScript(e, &residentHeroWaterStoneScript, heroWaterStonePlan) {
					t.Error("the resident did not start the original four-stone request")
					return
				}
				var landed, heldBoth bool
				for range 4500 {
					landed = landed || e.floor == 500 && e.x == 147 && e.y == 304
					heldBoth = heldBoth || w.hasItem(e, 18551) && w.hasItem(e, 18552)
					if e.eventNow(66) {
						break
					}
					now = now.Add(time.Second)
					if resident {
						if e.aiActor.resident.script == nil {
							break
						}
						w.stepResidentScript(e)
					} else {
						if e.assistTask == nil || e.assistTask.state != "running" {
							break
						}
						w.tickPlayerAssistTasks()
					}
				}
				if !landed || !heldBoth || !e.eventNow(64) || !e.eventDone(65) || !e.eventNow(66) ||
					!w.hasItem(e, 18553) || w.hasItem(e, 18551) || w.hasItem(e, 18552) {
					t.Errorf("original dispatch chain stalled on %d (%d,%d), valley landing=%t, held both=%t, events=%q/%q",
						e.floor, e.x, e.y, landed, heldBoth, e.char.NowEvents, e.char.EndEvents)
				}
			})
		})
	}
}

func TestResidentHeroWaterStoneGathersCertificateAndDeliversRuu(t *testing.T) {
	w, _, game := setup(t)
	catalog := filepath.Join(t.TempDir(), "scripts.json")
	if err := os.WriteFile(catalog, []byte(`{"version":1,"programs":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		if _, err := w.LoadAIResidentScripts(catalog); err != nil {
			t.Error(err)
			return
		}
		w.rnd = rand.New(rand.NewPCG(61, 13))
		w.Rules.ShareExp = true
		w.Rules.EncounterRate = 0
		w.Rules.DropRate = 100
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 5532, 29, 8)
		e.char.Level, e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 100, 600, 950, 500, 400
		e.char.Gold, e.char.Charm, e.char.Luck = 10_000, 60, 5
		e.char.HP, _ = w.maxHPMP(e)
		e.pets.Battle = -1
		for _, id := range []int{20465, 1826, 1827} {
			def := game.Items[id]
			item := w.newItem(def)
			slot := w.playerEquipSlot(e, def)
			if err := w.canEquip(e, item, slot); err != nil {
				t.Errorf("prepared resident could not equip item %d: %v", id, err)
				return
			}
			e.inv[slot] = item
		}
		e.assist.medicine, e.assist.healHP, e.assist.petHP = true, 65, 65
		for range 14 {
			w.addItem(e.inv, w.newItem(game.Items[12531]))
		}
		e.setEventNow(64)
		e.setEventNow(66)
		e.setEventDone(63)
		e.setEventDone(65)
		w.addItem(e.inv, w.newItem(game.Items[2414]))
		w.addItem(e.inv, w.newItem(game.Items[18553]))
		plan, ok := playerAssistPlan("quest:hero-water-stone")
		program := w.aiActors.activityScripts[plan.ID]
		if !ok || program == nil || !w.startResidentActivityScript(e, program, plan.ID) {
			t.Error("resident could not start from the original Ruu recruitment")
			return
		}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		var ruu *Pet
		var trace []string
		var miningWins, petWins int
		var reachedCertificate bool
		for tick := range 35_000 {
			now = now.Add(time.Second)
			reachedCertificate = reachedCertificate || w.hasItem(e, 2474)
			if ruu == nil {
				_, ruu = activityPracticePet(e, 1483)
				if ruu != nil && ruu.Level != 1 {
					t.Errorf("native recruitment must begin with level-one Ruu, got %d", ruu.Level)
					return
				}
			}
			if e.eventDone(55) || e.aiActor.resident.script == nil {
				break
			}
			if tick%700 == 0 {
				trace = append(trace, fmt.Sprintf("%d:%d(%d,%d) %s", tick, e.floor, e.x, e.y, p.goal))
			}
			mining := e.floor == 10603 && !reachedCertificate && w.countItem(e, 2471) < 5
			w.Rules.EncounterRate = 0
			if mining || e.floor == 100 && reachedCertificate {
				w.Rules.EncounterRate = 3
			}
			if reachedCertificate {
				w.Rules.DropRate = 0.000001
			}
			if fight := e.fight; fight != nil {
				area := fight.room.practiceArea
				w.aiBattleCommands(e)
				w.tryResolve(fight.room)
				if e.fight == nil && area != nil {
					if area.Index == 239 {
						miningWins++
						// Exclude unrelated drops from this accelerated resource replay.
						for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
							if item := e.inv[slot]; item != nil && !slices.Contains([]int{2414, 2471, 2477, 12531, 18553}, item.ID) {
								e.inv[slot] = nil
							}
						}
					} else if ruu != nil && w.petAt(e, fight.pet) == ruu {
						petWins++
					}
				}
				continue
			}
			if !now.Before(p.nextStep) {
				w.stepResidentScript(e)
			}
		}
		if ruu == nil || ruu.Level != 30 || !e.eventDone(55) || !e.eventDone(66) || !w.hasItem(e, 18554) ||
			w.hasItem(e, 2474) || !w.hasItem(e, 18553) || !reachedCertificate || miningWins == 0 || petWins == 0 ||
			slices.Contains(e.pets.Pets[:], ruu) {
			level := 0
			if ruu != nil {
				level = ruu.Level
			}
			t.Logf("resident route trace: %v", trace[max(0, len(trace)-12):])
			for i := len(p.history) - 1; i >= 0; i-- {
				if p.history[i].Kind == "脚本暂停" || p.history[i].Kind == "任务卡关" {
					t.Log(p.history[i].Text)
					break
				}
			}
			t.Errorf("Ruu route incomplete at %d (%d,%d): Ruu Lv.%d, battles=%d/%d, certificate ever held=%t, events=%s/%s, status=%s",
				e.floor, e.x, e.y, level, miningWins, petWins, reachedCertificate, e.char.NowEvents, e.char.EndEvents, p.goal)
		}
	})
	if w.Panics() != 0 {
		t.Fatalf("resident Ruu route triggered %d world panics", w.Panics())
	}
}

func TestHeroWaterStoneTitanHandoffProtectsSpareCertificates(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "titan-spare-certificate", 5532, 31, 14)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.setEventNow(55)
		e.setEventNow(64)
		e.setEventDone(63)
		ruu := w.petFromEnemy(game.Battle.Enemies[1483])
		ruu.Level = 30
		w.addPet(e, ruu)
		w.addItem(e.inv, w.newItem(game.Items[2474]))
		plan, ok := playerAssistPlan("quest:hero-water-stone")
		if !ok {
			t.Error("missing the water-stone activity")
			return
		}
		if step, ok := w.nativeActivityStep(e, plan); !ok || step.Blocked != "" || step.Target.NPC != "poru/team01" {
			t.Errorf("one certificate should be eligible for Titan hand-in: %+v", step)
		}
		w.addItem(e.inv, w.newItem(game.Items[2474]))
		if step, ok := w.nativeActivityStep(e, plan); !ok || !strings.Contains(step.Blocked, "只携带一份采石鉴定书") || !strings.Contains(step.Blocked, "不要丢弃") {
			t.Errorf("the script must protect a spare certificate from the native all-items hand-in: %+v", step)
		}
	})
}

func TestHeroRuuTrainingResumesOverNativeMineReturn(t *testing.T) {
	for _, resident := range []bool{false, true} {
		t.Run(fmt.Sprintf("resident=%t", resident), func(t *testing.T) {
			w, db, game := setup(t)
			c := newChar(t, db, "ruu-mine-return", 100, 493, 453)
			client := &fakeClient{}
			w.Enter(c, client)
			w.Do(func() {
				// Keep checkpoint setup, script startup and manual ticks together
				// so the world loop cannot advance the resident between them.
				clock, now := w.now, w.now()
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0.000001
				e := w.players[int(c.ID)]
				if resident {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 100, 493, 453)
				}
				e.char.Level, e.char.Charm = 120, 100
				e.setEventDone(63)
				e.setEventDone(65)
				e.setEventDone(66)
				e.setEventNow(64)
				e.setEventNow(55)
				for _, item := range []int{2414, 18553, 2474} {
					w.addItem(e.inv, w.newItem(game.Items[item]))
				}
				pet := w.petFromEnemy(game.Battle.Enemies[1483])
				if resident {
					pet.HeroRecruit, pet.Owner = 55, e.char.ID
				}
				pet.Level = 6
				w.addPet(e, pet)
				if resident {
					if !w.startResidentActivityScript(e, &residentHeroWaterStoneScript, heroWaterStonePlan) {
						t.Error("resident did not start from the recorded Ruu checkpoint")
						return
					}
				} else {
					task, result := w.startAssistTask(e, proto.AssistTaskControl{
						ID: playerQuestPrefix + heroWaterStonePlan, ConfirmPet: true, ConfirmItems: []int{2474},
					})
					if task == nil || task.state != "running" {
						t.Errorf("player assist did not start from the recorded Ruu checkpoint: %+v", result)
						return
					}
				}
				for range 1800 {
					if w.atActivityPractice(e, 26) {
						return
					}
					now = now.Add(time.Second)
					if resident {
						if e.aiActor.resident.script == nil {
							break
						}
						if !now.Before(e.aiActor.nextStep) {
							w.stepResidentScript(e)
						}
					} else {
						if e.assistTask == nil || e.assistTask.state != "running" {
							break
						}
						w.tickPlayerAssistTasks()
					}
				}
				t.Errorf("Ruu did not reach the second practice area from the mine route, ended at %d (%d,%d)", e.floor, e.x, e.y)
			})
			if w.Panics() != 0 {
				t.Errorf("world panics: %d", w.Panics())
			}
		})
	}
}

// poru/team01 gives all three items in the same exchange, not just
// the pass used for the next water-stone step.
func titanRewardCounts(w *World, e *entity) [3]int {
	return [3]int{w.countItem(e, 18554), w.countItem(e, 18555), w.countItem(e, 18556)}
}

func TestPlayerTitanHandInCapacity(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		free                    int
		equipped, confirm, done bool
	}{
		{"one slot", 1, false, true, false},
		{"exact fit", 2, false, true, true},
		{"extra equipped certificate", 3, true, true, false},
		{"no pet consent", 3, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, game := setup(t)
			c := newChar(t, db, "titan-hand-in", 5532, 31, 14)
			w.Enter(c, &fakeClient{})
			id := int(c.ID)
			var ruu *Pet
			var cert, spare *Item
			w.Do(func() {
				e := w.players[id]
				e.char.Level = 80
				e.setEventNow(64)
				e.setEventNow(55)
				for _, ev := range []int{63, 65, 66} {
					e.setEventDone(ev)
				}
				ruu = w.petFromEnemy(game.Battle.Enemies[1483])
				ruu.Level = 30
				w.addPet(e, ruu)
				cert = w.newItem(game.Items[2474])
				e.inv[data.EquipSlots] = cert
				if tc.equipped {
					spare = w.newItem(game.Items[2474])
					e.inv[0] = spare
				}
				for i := data.EquipSlots + 1; i < data.ItemSlots-tc.free; i++ {
					e.inv[i] = w.newItem(game.Items[18553])
				}
				if w.freeBagSlots(e) != tc.free {
					t.Error("bad capacity fixture")
				}
			})
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: "quest:hero-water-stone", ConfirmPet: tc.confirm, ConfirmItems: []int{2474}})
			w.Do(func() {
				e := w.players[id]
				w.tickPlayerAssistTasks()
				rewards := titanRewardCounts(w, e)
				if tc.done {
					if !e.eventDone(55) || w.hasItem(e, 2474) || slices.Contains(e.pets.Pets[:], ruu) || rewards != [3]int{1, 1, 1} || w.freeBagSlots(e) != 0 {
						t.Errorf("hand-in incomplete: event=%v rewards=%v free=%d", e.eventDone(55), rewards, w.freeBagSlots(e))
					}
				} else if e.eventDone(55) || !e.eventNow(55) || e.inv[data.EquipSlots] != cert || tc.equipped && e.inv[0] != spare || !slices.Contains(e.pets.Pets[:], ruu) || rewards != [3]int{} {
					t.Errorf("blocked exchange changed state: rewards=%v", rewards)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}

func TestResidentHeroWaterStoneTitanRechecksSpareCertificate(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 5532, 29, 8)
		e.char.Level, e.char.Charm, e.char.Gold = 100, 60, 10000
		for _, id := range []int{2414, 18553} {
			w.addItem(e.inv, w.newItem(game.Items[id]))
		}
		e.setEventDone(63)
		e.setEventDone(65)
		e.setEventDone(66)
		e.setEventNow(64)
		e.setEventNow(55)
		ruu := w.petFromEnemy(game.Battle.Enemies[1483])
		ruu.HeroRecruit, ruu.Owner = 55, e.char.ID
		ruu.Level = 30
		w.addPet(e, ruu)
		w.addItem(e.inv, w.newItem(game.Items[2474]))
		run := func() {
			for range 60 {
				if e.aiActor.resident.script == nil || e.eventDone(55) {
					break
				}
				now = now.Add(time.Second)
				if !now.Before(e.aiActor.nextStep) {
					w.stepResidentScript(e)
				}
			}
		}
		if !w.startResidentActivityScript(e, &residentHeroWaterStoneScript, heroWaterStonePlan) {
			t.Error("resident could not start the Titan hand-in")
			return
		}
		r := e.aiActor.resident
		original := r.script
		// Another certificate arrives after planning, before the first dialogue.
		w.addItem(e.inv, w.newItem(game.Items[2474]))
		run()
		if original == nil || r.script != original || !strings.Contains(r.review, "只携带一份采石鉴定书") ||
			!e.eventNow(55) || e.eventDone(55) ||
			w.countItem(e, 2474) != 2 || titanRewardCounts(w, e) != [3]int{} || !slices.Contains(e.pets.Pets[:], ruu) {
			t.Errorf("extra certificate did not stop the hand-in safely: %s", e.aiActor.goal)
			return
		}
		// Fixture-only change. The actual certificate cannot be deposited.
		if !w.takeItems(e, []itemNeed{{ID: 2474, N: 1}}, false) {
			t.Errorf("fixture could not remove the spare certificate")
			return
		}
		run()
		if !e.eventDone(55) || w.hasItem(e, 2474) || titanRewardCounts(w, e) != [3]int{1, 1, 1} || slices.Contains(e.pets.Pets[:], ruu) {
			t.Errorf("single-certificate hand-in incomplete: %s", e.aiActor.goal)
		}
	})
	if n := w.Panics(); n != 0 {
		t.Fatalf("world panics: %d", n)
	}
}

func TestHeroMaterialAdvice(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "hero-storage", 5532, 31, 14)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		for _, id := range []int{2474, 2478} {
			if !strings.Contains(w.heroMaterialAdvice(e, id), "缺少") {
				t.Error("missing material")
			}
			first, second := w.newItem(game.Items[id]), w.newItem(game.Items[id])
			e.inv[0] = first
			if !strings.Contains(w.heroMaterialAdvice(e, id), "卸下") {
				t.Error("equipment")
			}
			e.inv[0] = nil
			e.inv[data.EquipSlots], e.inv[data.EquipSlots+1] = first, second
			gold := e.char.Gold
			got := w.heroMaterialAdvice(e, id)
			t.Logf("item=%d %s", id, got)
			if !strings.Contains(got, "不要丢弃") || strings.Contains(got, "寄存多余材料") != poolable(game.Items[id]) {
				t.Errorf("advice %s", got)
			}
			if e.inv[data.EquipSlots] != first || e.inv[data.EquipSlots+1] != second || e.char.Gold != gold || e.char.Pool != "" {
				t.Error("consultation mutated state")
			}
			e.char.Pool = poolString(slices.Repeat([]*Item{first}, itemPoolLimit(e)))
			if !strings.Contains(w.heroMaterialAdvice(e, id), "暂停") {
				t.Error("no room")
			}
			e.char.Pool = ""
			e.inv[data.EquipSlots], e.inv[data.EquipSlots+1] = nil, nil
		}
	})
}
