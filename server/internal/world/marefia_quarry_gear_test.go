package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentMarefiaQuarryCounter(t *testing.T) {
	for _, tc := range []string{"buy", "none", "lost-ticket", "busy"} {
		t.Run(tc, func(t *testing.T) {
			w, p, e, now := residentExchangeFixture(t)
			loadSealLibrary(t, w, false)
			choice := "item:20739"
			if tc == "none" {
				choice = "none"
			}
			model := spendModel{reply: `{"choice":"` + choice + `"}`, seen: make(chan string, 2)}
			w.Do(func() {
				w.Rules.EncounterRate = 1
				e.char.Level, e.char.Charm = 80, 100
				e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 90, 65, 60, 40
				e.setEventDone(4)
				e.setEventDone(70)
				for _, id := range []int{810, 1111, 210} {
					d := w.game.Items[id]
					e.inv[data.EquipSlot(d.Type)] = w.newItem(d)
				}
				e.char.HP, e.char.MP = w.maxHPMP(e)
				m := w.petFromEnemy(w.game.Battle.Enemies[1479])
				m.bindMarefiaOwner(e.char.ID)
				m.Level, m.LimitLevel = 60, 60
				v := petFromFighter(enemyFighter(w, w.game.Battle.Enemies[1], 80, 10), e.char.ID)
				v.VariableAI, v.HP = 10000, w.petMaxHP(v)
				e.pets.Pets[0], e.pets.Pets[1], e.pets.Battle = m, v, 0
				w.addItem(e.inv, w.newItem(w.game.Items[19624]))
				ticket := w.addItem(e.inv, w.newItem(w.game.Items[13065]))
				r := p.resident
				r.training.points = 1250
				r.disposition.Risk = 2
				w.EnableFixedResidentLevelingCampaign()
				e.char.Level = 69
				if !w.fixedResidentLeveling(e) || w.quarryAtHome(e) || w.stepQuarryExchange(e) || e.pets.Battle != 0 || r.ledger.Spent != 0 {
					t.Error("diverted fixed training")
					return
				}
				e.char.Level = 80
				w.UseAIDialogue(t.Context())
				w.UseAIActorBrain(NewAIDialogue(model, 300, "", "").NewActorBrain())
				if tc == "busy" {
					fillModelBudget(w.aiActors.brain, w.now())
				}
				previous := p.nextStep
				started := w.stepQuarryExchange(e)
				if tc == "busy" {
					if started || r.spendPending || r.ledger.Spent != 0 || !p.nextStep.Equal(previous) || w.aiActors.spendFunnel.ModelBusy != 1 {
						t.Error("busy counter")
					}
					return
				}
				if !started || !r.spendPending || !p.nextStep.After(now.Add(2*time.Second)) || p.nextStep.After(now.Add(10*time.Second)) {
					t.Errorf("missing counter hold, battle=%d risk=%d eligible=%t", e.pets.Battle, w.quarryRisk(e), w.quarryCustomer(e) != nil)
					return
				}
				// Delivery is queued behind this world turn.
				*now = now.Add(2 * time.Second)
				// Drive exactly one turn. Keep the fixture’s background tick paused
				// so it cannot reschedule the actor between callback and assertion.
				w.stepAIActors(*now, false, true, false)
				if e.pets.Battle != 1 || !w.residentAtExchangeCounter(e) || r.ledger.Spent != 0 {
					t.Error("left before reply")
				}
				if tc == "lost-ticket" {
					e.inv[ticket] = nil
				}
			})
			if t.Failed() || tc == "busy" {
				return
			}
			select {
			case message := <-model.seen:
				if !strings.Contains(message, "item:20739") || !strings.Contains(message, "采石场") {
					t.Fatal("missing option")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("no model call")
			}
			for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				done := false
				w.Do(func() {
					done = !p.resident.spendPending
					if !done {
						return
					}
					want := 0
					if tc == "buy" {
						want = 1
					}
					if w.countItem(e, quarryArmour) != want || p.resident.ledger.ItemSpent != float64(120*want) || p.nextStep.After(*now) {
						t.Errorf("delivery %v %v", p.resident.ledger.ItemSpent, p.nextStep.Sub(*now))
					}
				})
				if done {
					return
				}
			}
			t.Fatal("missing counter reply")
		})
	}
}

func TestResidentSceneryEnergy(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, _ := kaluTestResident(w)
		w.EnableAIResidentExpeditions()
		w.placeOnFloor(e, 30306, 38, 6, 0)
		def := g.Items[quarryArmour]
		slot := data.EquipSlot(def.Type)
		e.inv[slot] = w.newItem(def)
		maxHP, maxMP := w.maxHPMP(e)
		e.char.HP = maxHP / 4
		policy := basicResidentFieldRecovery()
		policy.setEncounterThresholds(40, 80)
		reserve := policy.mp * maxMP / 100
		spell, cost, _ := w.residentHealingSpirit(e, maxHP-e.char.HP, maxMP-reserve, false, false)
		if spell != slot || cost != 40 || reserve <= 1 {
			t.Fatal("quarry spirit", spell, cost, reserve)
		}
		e.char.MP = cost + reserve - 1
		task := &playerAssistTask{state: "running", residentFieldRecovery: policy}
		run := &residentSharedAssist{task: task, entity: e, id: mmQuarryFull}
		e.assistTask = task
		e.aiActor.resident.sharedAssist = run
		dose := w.newItem(g.Items[1512])
		s := w.addItem(e.inv, dose)
		if s < 0 {
			t.Fatal("missing MP potion")
		}
		noUse := func(name string) {
			t.Helper()
			before := e.char.MP
			if w.rechargeSceneryEscort(e, task, policy) || e.char.MP != before || e.inv[s] != dose {
				t.Fatal(name)
			}
		}
		run.id = "giiru-forde-training"
		noUse("other route")
		run.id = mmQuarryFull
		run.closed = true
		noUse("closed")
		run.closed = false
		run.entity = nil
		noUse("detached")
		run.entity = e
		old := e.inv[slot]
		e.inv[slot] = nil
		noUse("no spirit")
		e.inv[slot] = old
		e.char.MP++
		noUse("exact reserve")
		e.char.MP--
		dose.QuestReward = true
		noUse("protected reward")
		dose.QuestReward = false
		policy.medicine = false
		noUse("medicine disabled")
		policy.medicine = true
		policy.spirits = false
		noUse("spirit disabled")
		policy.spirits = true
		before := e.char.HP
		if w.tickFieldRecovery(e) || task.encounterRecovery.reason != "no_recovery" {
			t.Fatal("expected an energy shortfall")
		}
		if !w.rechargeSceneryEscort(e, task, policy) || e.char.MP < cost+reserve || e.inv[s] != nil || e.char.HP != before || e.assistTask != task || e.x != 38 || e.y != 6 {
			t.Fatal("lost route or consumed wrong supply", e.char.MP)
		}
		charged := e.char.MP
		if !w.tickFieldRecovery(e) || e.char.MP != charged-cost || e.char.HP <= before || e.char.MP < reserve || e.assistTask != task {
			t.Fatal("healing or reserve", e.char.HP, e.char.MP)
		}
		// A completed final dose must not require another potion to
		// resume the held script. Below the threshold, fail closed.
		task.recoveryHold = "hp"
		task.encounterRecovery.reason = "recovering"
		e.char.MP = 0
		e.char.HP = (maxHP*policy.resumeAt + 99) / 100
		if w.residentCanFieldRecover(e) {
			t.Fatal("unexpected spare dose")
		}
		if ok, why := w.residentSharedAssistWait(e, run, time.Second); !ok || why != "" {
			t.Fatal("last dose", why)
		}
		if ok, _ := w.residentSharedAssistWait(e, run, residentSharedAssistPatience); ok {
			t.Fatal("wait extended past deadline")
		}
		e.char.HP--
		if ok, why := w.residentSharedAssistWait(e, run, time.Second); ok || why != "缺少补给" {
			t.Fatal("still hurt", why)
		}

	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestResidentDanaRation(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kaluTestResident(w)
		w.EnableAIResidentExpeditions()
		w.placeOnFloor(e, 31701, 12, 61, 0)
		e.pets.Battle = 0
		m.Level, m.LimitLevel = 64, 65
		r := e.aiActor.resident
		r.practicePet = m
		hp, mp := w.maxHPMP(e)
		e.char.HP, e.char.MP = hp/2, (mp+1)/2+20
		energy := w.addItem(e.inv, w.newItem(g.Items[1513]))
		dose := w.addItem(e.inv, w.newItem(g.Items[1506]))
		if energy < 0 || dose < 0 {
			t.Fatal("stock")
		}
		reject := func(name string) {
			t.Helper()
			before := e.inv.String()
			life := e.char.HP
			if w.useDanaRation(e, 0, hp-e.char.HP, 10) || e.inv.String() != before || e.char.HP != life {
				t.Fatal(name)
			}
		}
		reject("retains half MP")
		e.char.MP--
		r.practicePet = nil
		reject("not practicing")
		r.practicePet = m
		e.inv[dose].QuestReward = true
		reject("protected")
		e.inv[dose].QuestReward = false
		e.toxicated = true
		reject("toxicated")
		e.toxicated = false
		spare := w.addItem(e.inv, w.newItem(g.Items[1513]))
		if spare < 0 {
			t.Fatal("spare")
		}
		reject("spare dose")
		e.inv[spare] = nil
		before := e.char.MP
		// useRecoveryField stores a full health bar as -1.
		if !w.useDanaRation(e, 0, hp-e.char.HP, 10) || e.char.MP != before || decisionHP(e.char.HP, hp) <= 50 || e.inv[dose] != nil || e.inv[energy] == nil {
			t.Fatal("failed to preserve last energy dose", e.char.HP, hp, e.char.MP, before, e.inv[dose] != nil, e.inv[energy] != nil)
		}
		reject("no health dose")
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestResidentDanaPractice(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kaluTestResident(w)
		w.EnableAIResidentExpeditions()
		w.placeOnFloor(e, 30007, 15, 6, 0)
		e.noenemy = 0
		e.pets.Battle = 0
		m.Level, m.LimitLevel = 77, 79
		r := e.aiActor.resident
		r.practicePet = m
		r.activity = activityPetPractice
		e.aiActor.goal = marefiaPracticeGoal(m)
		if w.assistReducesWild(e) {
			t.Fatal("training with travel reduction")
		}
		r.returning = true
		if !w.assistReducesWild(e) {
			t.Fatal("return")
		}
		r.returning = false
		e.pets.Battle = 2
		if !w.assistReducesWild(e) {
			t.Fatal("escort")
		}
		e.pets.Battle = 0
		r.activity = ""
		if !w.assistReducesWild(e) {
			t.Fatal("idle")
		}
		r.activity = activityPetPractice
		gear := g.Items[24140]
		e.inv[data.EquipSlot(gear.Type)] = w.newItem(gear)
		dose := w.addItem(e.inv, w.newItem(g.Items[1506]))
		if dose < 0 || !w.finalMarefiaReady(e) {
			t.Fatal("spirit setup")
		}
		m.HP = w.petMaxHP(m) * 4 / 5
		old, mp, reserve := m.HP, e.char.MP, e.inv[dose]
		if !w.recoverResidentFieldPet(e) || m.HP <= old || e.char.MP != mp || e.inv[dose] != reserve || w.countItem(e, 1506) != 1 {
			t.Fatal("free spirit", m.HP, old)
		}
		e.inv[data.EquipSlot(gear.Type)] = nil
		m.HP = old
		if !w.recoverResidentFieldPet(e) || m.HP <= old || e.inv[dose] != nil {
			t.Fatal("no spell fallback", m.HP, old)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
