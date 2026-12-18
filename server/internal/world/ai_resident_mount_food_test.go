package world

import (
	"strings"
	"testing"
	"time"
)

func mountFoodFixture(t *testing.T, w *World, e *entity) *Pet {
	t.Helper()
	p := e.aiActor
	e.char.Sprite, e.char.Charm = 100005, 100
	r := p.resident
	r.training.points = 100
	veteran := w.residentLevelOnePet(w.residentTemplateEnemy(161), e.char.ID)
	veteran.Level, veteran.VariableAI = 20, 10000
	m := w.petFromEnemy(w.game.Battle.Enemies[w.aiActorMountEnemy(e)])
	m.Owner, m.Level, m.GetLevel, m.VariableAI = e.char.ID, 16, 1, -2500
	m.Vital, m.Str, m.Tgh, m.Dex = 6000, 6000, 6000, 6000
	m.ModAI = 100
	m.HP = w.petMaxHP(m)
	e.pets.Pets[0], e.pets.Pets[1], e.pets.Battle, e.pets.Ride = veteran, m, 0, -1
	if w.residentMountFoodNeed(e) != m {
		t.Fatalf("no mount need: %s, loyalty %d", w.rideRequirements(e, m, false), w.petLoyalty(e, m))
	}
	return m
}

func TestResidentMountFoodExchange(t *testing.T) {
	w, p, e, _ := residentExchangeFixture(t)
	w.Do(func() {
		m := mountFoodFixture(t, w, e)
		r := p.resident
		// A second, weaker mount is closer to 100 but would hurt combat.
		weak := *m
		weak.Str, weak.Tgh, weak.Dex, weak.Vital, weak.VariableAI = 1, 1, 1, 1, -500
		weak.HP = w.petMaxHP(&weak)
		e.pets.Pets[2] = &weak
		if w.petLoyalty(e, &weak) <= w.petLoyalty(e, m) || w.residentMountFoodNeed(e) != m {
			t.Fatal("preferred a weaker mount just for loyalty")
		}
		gold := e.char.Gold
		if !w.stepResidentBehaviorSpend(e) || r.ledger.Spent != 10 || len(r.ledger.Items) != 1 {
			t.Fatalf("not bought: %+v", r.ledger.Entries)
		}
		if w.residentMountFoodNeed(e) != nil {
			t.Fatal("food already held")
		}
		if !w.stepResidentPetCare(e) || w.petLoyalty(e, m) != 100 || e.char.Gold != gold {
			t.Fatalf("feeding failed, loyalty %d", w.petLoyalty(e, m))
		}
		w.maintainAIActorMount(e)
		if e.pets.Ride != 1 || e.pets.Battle != 0 {
			t.Fatal("did not mount after feeding")
		}
	})
}

func TestResidentMountFoodGuards(t *testing.T) {
	w, p, e, now := residentExchangeFixture(t)
	w.Do(func() {
		m := mountFoodFixture(t, w, e)
		r := p.resident
		r.training.points = 9
		if w.stepResidentBehaviorSpend(e) || r.ledger.Spent != 0 {
			t.Fatal("spent beyond budget")
		}
		*now = now.Add(residentSpendCheckGap)
		r.training.points = 100
		r.ledger.Last = map[string]time.Time{residentCooldownKey("item:E"): *now}
		if w.stepResidentBehaviorSpend(e) || r.ledger.Spent != 0 {
			t.Fatal("other purchase on food cooldown")
		}
		m.Str, m.Tgh, m.Dex, m.Vital = 1, 1, 1, 1
		if w.residentMountFoodNeed(e) != nil {
			t.Fatal("spent on a weak mount")
		}
	})
}

func TestResidentMountFoodModel(t *testing.T) {
	for _, stale := range []bool{false, true} {
		w, p, e, _ := residentExchangeFixture(t)
		model := spendModel{reply: `{"choice":"item:1598","reason":"补骑宠忠诚"}`, seen: make(chan string, 2)}
		w.Do(func() {
			m := mountFoodFixture(t, w, e)
			w.UseAIDialogue(t.Context())
			w.UseAIActorBrain(NewAIDialogue(model, 300, "", "").NewActorBrain())
			w.stepResidentBehaviorSpend(e)
			if stale {
				m.VariableAI = 10000
			}
		})
		select {
		case in := <-model.seen:
			if !strings.Contains(in, "忠诚 +30") || !strings.Contains(in, "75/100") || !strings.Contains(in, "item:1598") {
				t.Fatal("missing food context")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("model not asked")
		}
		done := false
		for end := time.Now().Add(5 * time.Second); !done && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			w.Do(func() {
				done = !p.resident.spendPending
				if done && (stale && p.resident.ledger.Spent != 0 || !stale && (p.resident.ledger.Spent != 10 || w.countItem(e, 1598) != 1)) {
					t.Errorf("stale=%v spent=%v", stale, p.resident.ledger.Spent)
				}
			})
		}
		if !done {
			t.Fatal("missing model response")
		}
	}
}
