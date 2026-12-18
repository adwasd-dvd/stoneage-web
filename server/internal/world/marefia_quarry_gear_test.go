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
