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

		shop := &entity{name: "店"}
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
			// A battle starts and the human issues commands in it.
			human.fight = &fight{room: &battleRoom{}}
			w.observeHumanBattleStart(human)
			for _, kind := range commands {
				w.observeHumanBattleCommand(human, kind)
			}
			human.fight = nil
			// Two potions used, then one bought at a shop.
			used := 0
			for i := range human.inv {
				if used < 2 && human.inv[i] != nil && isBattleRecovery(w.itemDef(human.inv[i])) {
					w.useUp(human, i)
					used++
				}
			}
			*now = now.Add(5 * time.Minute)
			if !w.shopBuyUnits(human, shop, shopGood{def: medicine, fame: -1}, 1, 0, false) {
				t.Fatal("shop purchase failed")
			}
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
			band.UsedSum != 2 || band.BoughtSum != 1 || band.RestockSessions != 1 || band.Stationary != 1 ||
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
		raw, _ := db.GetKV(t.Context(), "assist-learned-human-habits:v2:1")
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

// habitWorld enters a human with sparring company already in the party.
func habitWorld(t *testing.T, name string, partners int) (*World, int, []*aiActorProfile, store.Store) {
	t.Helper()
	w, db, game := setup(t)
	x, y := walkableAt(t, game, fishingVillage)
	char := newChar(t, db, name, fishingVillage, x, y)
	char.Level = 12
	w.Enter(char, &fakeClient{})
	id := int(char.ID)
	var company []*aiActorProfile
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.aiActors.nextTick = w.now().Add(24 * time.Hour)
		human := w.players[id]
		human.fs |= fsParty
		for range partners {
			p := w.newSummonSparring(human)
			if p == nil {
				t.Fatal("could not create sparring resident")
			}
			w.aiActors.sparring = append(w.aiActors.sparring, p)
			p.sparringFor = human
			w.attachCompanion(human, p)
			company = append(company, p)
		}
	})
	return w, id, company, db
}

// Selling, dropping or looting potions is not use or restock; only items
// used up and shop purchases are, each as it happens, so a purchase and a
// use between two ticks are both kept. Stacks count by quantity.
func TestHumanHabitSuppliesCountUseAndPurchaseEvents(t *testing.T) {
	w, id, company, _ := habitWorld(t, "玩法补给", 1)
	w.Do(func() {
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
		w.observeHumanHabits()
		s := w.aiActors.habitSessions[human]
		if s == nil || s.carried != 4 {
			t.Fatalf("session must start carrying four: %+v", s)
		}
		// Between two ticks: buy one and use one. The bag is unchanged.
		if !w.shopBuyUnits(human, &entity{name: "店"}, shopGood{def: medicine, fame: -1}, 1, 0, false) {
			t.Fatal("shop purchase failed")
		}
		w.useUp(human, slot)
		// Selling or dropping one, and a looted one, are neither.
		human.inv[slot].Pile--
		w.addItem(human.inv, w.newItem(medicine))
		w.observeHumanHabits()
		if s.used != 1 || s.bought != 1 || s.ranOut {
			t.Fatalf("use and purchase must both count, and nothing else: %+v", s)
		}
		// Using the last ones runs out, also after a purchase.
		for i := range human.inv {
			for human.inv[i] != nil && isBattleRecovery(w.itemDef(human.inv[i])) {
				w.useUp(human, i)
			}
		}
		if s.used != 5 || !s.ranOut {
			t.Fatalf("using up the bag must run out: %+v", s)
		}
		w.releaseCompanion(company[0])
		w.observeHumanHabits()
		band := w.aiActors.humanHabits["Lv.11-20"]
		if band == nil || band.UsedSum != 5 || band.BoughtSum != 1 || band.RanOutSessions != 1 || band.CarriedSum != 4 {
			t.Fatalf("band: %+v", band)
		}
	})
}

// Battles and commands are attributed when they happen: a battle that ends
// before the next tick still counts with its commands, a command right after
// the company left does not, and two sparring residents make one session
// and one battle.
func TestHumanHabitBattlesAndCommandsByEvent(t *testing.T) {
	w, id, company, _ := habitWorld(t, "玩法战斗", 2)
	w.Do(func() {
		human := w.players[id]
		// No tick yet: the battle start itself opens the session.
		room := &battleRoom{}
		human.fight = &fight{room: room}
		w.observeHumanBattleStart(human)
		w.observeHumanBattleStart(human) // a second start message for the same room
		w.observeHumanBattleCommand(human, "attack")
		human.fight = nil
		s := w.aiActors.habitSessions[human]
		if s == nil || s.battles != 1 || s.commands["attack"] != 1 || len(w.aiActors.habitSessions) != 1 {
			t.Fatalf("a short battle between ticks must count once with its command: %+v", s)
		}
		// A command in a battle that started before the company joined is
		// not attributed.
		human.fight = &fight{room: &battleRoom{}}
		w.observeHumanBattleCommand(human, "guard")
		if s.commands["guard"] != 0 {
			t.Fatal("a command in an uncounted battle must not count")
		}
		w.observeHumanBattleStart(human)
		// Both partners leave; the next command, before any tick, is not
		// counted and closes the session.
		w.releaseCompanion(company[0])
		w.observeHumanBattleCommand(human, "item")
		if s.commands["item"] != 1 {
			t.Fatal("one partner still in the party keeps the session")
		}
		w.releaseCompanion(company[1])
		w.observeHumanBattleCommand(human, "escape")
		human.fight = nil
		if s.commands["escape"] != 0 || w.aiActors.habitSessions[human] != nil {
			t.Fatalf("a command after the company left must not count: %+v", s.commands)
		}
		band := w.aiActors.humanHabits["Lv.11-20"]
		if band == nil || band.Sessions != 1 || band.Battles != 2 || band.Commands["attack"] != 1 ||
			band.Commands["item"] != 1 || band.Commands["escape"] != 0 || band.Commands["guard"] != 0 {
			t.Fatalf("band: %+v", band)
		}
	})
}

// An unreadable saved book is neither cached empty nor overwritten.
func TestHumanHabitUnreadableBookIsNotOverwritten(t *testing.T) {
	w, id, company, db := habitWorld(t, "玩法存档", 1)
	saved := `{"Lv.11-20":{"sessions":4,"healHPSum":200}}`
	if err := db.PutKV(t.Context(), "assist-learned-human-habits:v2:1", saved); err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		human := w.players[id]
		failing := &habitReadFailStore{Store: db}
		w.db = failing
		w.observeHumanHabits()
		w.releaseCompanion(company[0])
		w.observeHumanHabits()
		if w.aiActors.humanHabits != nil || failing.puts != 0 || w.aiActors.summons.HabitSessions != 0 {
			t.Fatalf("an unreadable book must not be cached or overwritten: book=%v puts=%d",
				w.aiActors.humanHabits, failing.puts)
		}
		if _, ok := w.learnedHumanRecovery(12); ok {
			t.Error("no learned setting while the book cannot be read")
		}
		w.db = db
		w.attachCompanion(human, company[0])
		w.observeHumanHabits()
		w.releaseCompanion(company[0])
		w.observeHumanHabits()
		band := w.aiActors.humanHabits["Lv.11-20"]
		if band == nil || band.Sessions != 5 || band.HealHPSum != 200 {
			t.Fatalf("saved samples should be kept and the new one added: %+v", band)
		}
	})
}

// A session opened by a supply event counts what was carried before it: a
// purchase is not carried in, and using the last potion was.
func TestHumanHabitFirstEventCountsStockBeforeIt(t *testing.T) {
	w, id, company, _ := habitWorld(t, "玩法首事件", 1)
	w.Do(func() {
		human := w.players[id]
		medicine := w.cheapestResidentMedicine()
		if medicine == nil {
			t.Fatal("no recovery item in data")
		}
		// Buy before the first AI tick.
		if !w.shopBuyUnits(human, &entity{name: "店"}, shopGood{def: medicine, fame: -1}, 2, 0, false) {
			t.Fatal("shop purchase failed")
		}
		s := w.aiActors.habitSessions[human]
		if s == nil || s.carried != 0 || s.bought != 2 {
			t.Fatalf("bought items are not carried in: %+v", s)
		}
		w.releaseCompanion(company[0])
		w.observeHumanHabits()
		for i := range human.inv {
			if human.inv[i] != nil && isBattleRecovery(w.itemDef(human.inv[i])) {
				human.inv[i] = nil
			}
		}
		// Use the last potion before the first AI tick of a new session.
		slot := w.addItem(human.inv, w.newItem(medicine))
		w.attachCompanion(human, company[0])
		w.useUp(human, slot)
		s = w.aiActors.habitSessions[human]
		if s == nil || s.carried != 1 || s.used != 1 || !s.ranOut {
			t.Fatalf("the last potion used was carried in: %+v", s)
		}
	})
}

func TestHumanHabitCappedMedicineIsNotUnlimited(t *testing.T) {
	w, db, game := setup(t)
	x, y := walkableAt(t, game, fishingVillage)
	c := newChar(t, db, "limited", fishingVillage, x, y)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		e := w.players[int(c.ID)]
		e.assist.fieldRecovery = fieldRecovery{medicine: true, limitMedicineHP: true, medicineHP: 40, healHP: 80}
		for range 3 {
			w.finishHumanHabitSession(e, &humanHabitSession{started: w.now()})
		}
		if policy, ok := w.learnedHumanRecovery(1); !ok || policy.medicine || policy.healHP != 80 {
			t.Errorf("learned %+v ok=%v", policy, ok)
		}
	})
}
