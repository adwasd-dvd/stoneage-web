package world

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"sa/server/internal/store"
)

func TestSparringResidentsLearnHumanBattleAndSupplyHabits(t *testing.T) {
	w, db, game := setup(t)
	x, y := walkableAt(t, game, fishingVillage)
	char := newChar(t, db, "玩法样本", fishingVillage, x, y)
	char.Level = 36
	w.Enter(char, &fakeClient{})
	id := int(char.ID)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.aiActors.adaptiveTraining = true
		w.aiActors.nextTick = w.now().Add(24 * time.Hour)
		now, restore := freezeClock(w)
		defer restore()
		human := w.players[id]
		human.fs |= fsParty
		medicine := w.cheapestResidentMedicine()
		if medicine == nil {
			t.Fatal("no recovery item in data")
		}

		// An ordinary resident companion is not a sparring observer.
		ordinary := w.spawnAIActor(w.aiActors.profiles[aiCompanionProfiles], human, 3)
		w.attachCompanion(human, ordinary.aiActor)
		w.observeHumanHabits()
		if len(w.aiActors.habitSessions) != 0 {
			t.Fatal("only sparring residents record human play samples")
		}
		w.releaseCompanion(ordinary.aiActor)

		session := func(heal, pause int, commands []string) {
			for range 3 {
				w.addItem(human.inv, w.newItem(medicine))
			}
			human.assist.fieldRecovery = fieldRecovery{healHP: heal, petHP: 60, mp: 20, medicine: true,
				pauseBelow: pause, resumeAt: pause + 40}
			human.assist.hunt = "stationary"
			p := w.newSummonSparring(human)
			if p == nil {
				t.Fatal("could not create sparring resident")
			}
			w.aiActors.sparring = append(w.aiActors.sparring, p)
			p.sparringFor = human
			w.attachCompanion(human, p)
			w.observeHumanHabits()
			for _, kind := range commands {
				w.observeHumanBattleCommand(human, kind)
			}
			human.fight = &fight{room: &battleRoom{}}
			w.observeHumanHabits()
			human.fight = nil
			// Two potions used, then one restocked at a shop.
			used := 0
			for i := range human.inv {
				if used < 2 && human.inv[i] != nil && isBattleRecovery(w.itemDef(human.inv[i])) {
					human.inv[i] = nil
					used++
				}
			}
			*now = now.Add(5 * time.Minute)
			w.observeHumanHabits()
			w.addItem(human.inv, w.newItem(medicine))
			w.observeHumanHabits()
			w.releaseCompanion(p)
			w.observeHumanHabits()
			w.tickSummonSparring(*now)
			w.tickSummonSparring(now.Add(summonSparringLinger))
			if p.entity != nil {
				t.Fatal("sparring resident should be recalled between sessions")
			}
			for i := range human.inv {
				if human.inv[i] != nil && isBattleRecovery(w.itemDef(human.inv[i])) {
					human.inv[i] = nil
				}
			}
		}
		session(70, 30, []string{"attack", "attack", "item"})
		band := w.aiActors.humanHabits["Lv.31-40"]
		if band == nil || band.Sessions != 1 || band.Battles != 1 || band.HealHPSum != 70 || band.PauseHPSum != 30 ||
			band.Commands["attack"] != 2 || band.Commands["item"] != 1 || band.CarriedSum != 3 ||
			band.UsedSum != 2 || band.RestockedSum != 1 || band.RestockSessions != 1 || band.Stationary != 1 ||
			band.MedicineOn != 1 || band.Minutes != 5 {
			t.Fatalf("unexpected aggregate sample: %+v", band)
		}
		if _, ok := w.learnedHumanRecovery(36); ok {
			t.Error("fewer than three sessions must not be offered as a learned setting")
		}
		session(80, 40, []string{"guard"})
		session(90, 50, nil)
		r, ok := w.learnedHumanRecovery(36)
		if !ok || r.healHP != 80 || r.pauseBelow != 40 || r.resumeAt != 80 || !r.medicine || r.spirits {
			t.Errorf("learned recovery should be the band mean, got %+v ok=%v", r, ok)
		}
		if w.aiActors.summons.HabitSessions != 3 {
			t.Errorf("habit sessions counted %d", w.aiActors.summons.HabitSessions)
		}
	})
	// The book is persisted through the save queue as aggregate counts only.
	var saved map[string]humanHabitBand
	for range 50 {
		raw, _ := db.GetKV(t.Context(), "assist-learned-human-habits:v1:1")
		if raw != "" && json.Unmarshal([]byte(raw), &saved) == nil && saved["Lv.31-40"].Sessions == 3 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if saved["Lv.31-40"].Sessions != 3 || saved["Lv.31-40"].Commands["guard"] != 1 {
		t.Fatalf("aggregate book not persisted: %+v", saved)
	}
	// A fresh book reads the saved samples back.
	w.Do(func() {
		w.aiActors.humanHabits = nil
		if r, ok := w.learnedHumanRecovery(40); !ok || r.healHP != 80 {
			t.Error("saved human habit samples must reload")
		}
	})
}

type habitReadFailStore struct {
	store.Store
	puts int
}

func (s *habitReadFailStore) GetKV(context.Context, string) (string, error) {
	return "", errors.New("store unavailable")
}

func (s *habitReadFailStore) PutKV(context.Context, string, string) error {
	s.puts++
	return nil
}

// Supplies are counted by quantity, a run-out after a restock still counts,
// and an unreadable saved book is neither cached empty nor overwritten.
func TestHumanHabitSupplyQuantityAndUnreadableBook(t *testing.T) {
	w, db, game := setup(t)
	x, y := walkableAt(t, game, fishingVillage)
	char := newChar(t, db, "玩法堆叠", fishingVillage, x, y)
	char.Level = 12
	w.Enter(char, &fakeClient{})
	id := int(char.ID)
	saved := `{"Lv.11-20":{"sessions":4,"healHPSum":200}}`
	if err := db.PutKV(t.Context(), "assist-learned-human-habits:v1:1", saved); err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		human := w.players[id]
		medicine := w.cheapestResidentMedicine()
		if medicine == nil {
			t.Fatal("no recovery item in data")
		}
		stack := w.newItem(medicine)
		stack.Pile = 4
		slot := w.addItem(human.inv, stack)
		if n := w.countRecoveryItems(human); n != 4 {
			t.Fatalf("a stack of four potions should count as four, got %d", n)
		}
		human.inv[slot] = nil

		finish := func() {
			// Starts empty, restocks two, then uses them up.
			s := &humanHabitSession{band: 1, started: w.now(), commands: map[string]int{}}
			w.aiActors.habitSessions = map[*entity]*humanHabitSession{human: s}
			observe := func() { s.observeSupply(w.countRecoveryItems(human)) }
			two := w.newItem(medicine)
			two.Pile = 2
			slot := w.addItem(human.inv, two)
			observe()
			human.inv[slot] = nil
			observe()
			if s.added != 2 || s.used != 2 || !s.ranOut {
				t.Fatalf("restocked-then-emptied session: %+v", s)
			}
			w.finishHumanHabitSession(human, s)
			delete(w.aiActors.habitSessions, human)
		}

		failing := &habitReadFailStore{Store: db}
		w.db = failing
		finish()
		if w.aiActors.humanHabits != nil || failing.puts != 0 || w.aiActors.summons.HabitSessions != 0 {
			t.Fatalf("an unreadable book must not be cached or overwritten: book=%v puts=%d",
				w.aiActors.humanHabits, failing.puts)
		}
		if _, ok := w.learnedHumanRecovery(12); ok {
			t.Error("no learned setting while the book cannot be read")
		}
		w.db = db
		finish()
		band := w.aiActors.humanHabits["Lv.11-20"]
		if band == nil || band.Sessions != 5 || band.HealHPSum != 200 || band.RanOutSessions != 1 ||
			band.RestockedSum != 2 || band.CarriedNoneStart != 1 {
			t.Fatalf("saved samples should be kept and the new one added: %+v", band)
		}
	})
}
