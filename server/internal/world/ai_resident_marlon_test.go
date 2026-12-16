package world

import (
	"log/slog"
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/battle"
)

func TestMarlonRoundTrip(t *testing.T)          { replayMarlon(t, false) }
func TestMarlonReloadBeforeHandIn(t *testing.T) { replayMarlon(t, true) }
func replayMarlon(t *testing.T, interrupt bool) {
	t.Helper()
	w, db, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.rnd = rand.New(rand.NewPCG(1283, 1))
		w.Rules.EncounterRate = 1
		a := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(a, 3400, 63, 48)
		e.char.Level, e.char.Charm, e.char.Gold = 90, 100, 3000
		e.char.Vital, e.char.Tgh, e.char.Str, e.char.Dex = 65, 50, 20, 45
		e.char.HP, e.char.MP = w.maxHPMP(e)
		// A level-one starter should not be sent across the island.
		if w.marlonReady(e) {
			t.Error("untrained starter qualified")
		}
		e.pets.Pets[0] = petFromFighter(enemyFighter(w, g.Battle.Enemies[307], 65, battle.EnemySlot(0)), e.char.ID)
		e.pets.Pets[0].HP = w.petMaxHP(e.pets.Pets[0])
		e.pets.Pets[0].Skills[0], e.pets.Pets[0].VariableAI = 626, 10000
		e.pets.Pets[1] = petFromFighter(enemyFighter(w, g.Battle.Enemies[308], 60, battle.EnemySlot(0)), e.char.ID)
		e.pets.Pets[1].HP = w.petMaxHP(e.pets.Pets[1])
		e.pets.Battle = 0
		now := w.now()
		w.now = func() time.Time { return now }
		r := a.resident
		if !w.marlonReady(e) {
			t.Errorf("not ready: slots=%d free=%d hp=%d", e.pets.freeCount(), w.freeBagSlots(e), e.char.HP)
			return
		}
		ranking := w.rankResidentActions(e, w.residentDecisionState(e))
		if ranking[0].Quest != marlonQuest {
			t.Errorf("unexpected choice %s", ranking[0].Quest)
			return
		}
		var seen, gotBait, fought, caught bool
		attempts := 0
		for i := 0; i < 2390; i++ {
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = 2
			if e.fight != nil {
				fought = true
				ft := e.fight
				w.aiBattleCommands(e)
				if ft.cmd != nil && ft.cmd.Kind == battle.Capture {
					attempts++
					if ft.b.F[ft.cmd.Target].Seed.TempNo != 524 {
						t.Error("off-target capture")
					}
				}
				w.resolveTurn(ft.room)
			} else {
				w.stepAIResident(e)
			}
			if !seen && r.marlon == nil {
				if i == 10 {
					t.Errorf("no selection, goal=%s intent=%s pos=%d %d,%d", a.goal, r.intent.Goal, e.floor, e.x, e.y)
					return
				}
				continue
			}
			if r.marlon == nil {
				if e.floor == 3412 && !r.leaveMarlonUntil.IsZero() {
					continue
				}
				break
			}
			seen = true
			gotBait = gotBait || w.hasItem(e, 2456)
			caught = caught || r.marlon.caught != nil
			if interrupt && caught && e.floor == 3412 {
				w.saveAIActor(e)
				return
			}
		}
		grapes := 0
		for i := 2451; i <= 2454; i++ {
			grapes += w.countItem(e, i)
		}
		if e.floor != 3400 || !seen || !gotBait || !fought || attempts == 0 || !caught || grapes != 1 || w.hasItem(e, 2455) || w.hasItem(e, 2456) || r.marlon != nil {
			if interrupt {
				t.Error("missing interruption point")
			}
			t.Errorf("seen=%t bait=%t battle=%t attempts=%d caught=%t grapes=%d floor=%d (%d,%d) goal=%s", seen, gotBait, fought, attempts, caught, grapes, e.floor, e.x, e.y, a.goal)
		}
		w.saveAIActor(e)
	})
	if t.Failed() {
		return
	}
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	next := New(g, db, slog.Default(), 1)
	defer close(next.saves)
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	next.EnableAIResidentExpeditions()
	p := next.aiActors.profiles[aiCompanionProfiles]
	e := next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
	grapes := 0
	for i := 2451; i <= 2454; i++ {
		grapes += next.countItem(e, i)
	}
	if interrupt {
		if e.floor != 3412 || p.resident.marlon != nil || next.startMarlon(e) || grapes != 0 || next.hasItem(e, 2456) {
			t.Error("resumed interrupted hand-in")
		}
		n := 0
		for _, pet := range e.pets.Pets {
			if marlonPet(pet) && pet.FreeName == "" && pet.Owner == e.char.ID {
				n++
			}
		}
		if n != 1 {
			t.Errorf("protected catches = %d", n)
		}
	} else {
		if e.floor != 3400 || grapes != 1 || next.hasItem(e, 2456) || next.marlonReady(e) {
			t.Error("unexpected reward or repeated offer after reloading")
		}
		for _, pet := range e.pets.Pets {
			if marlonPet(pet) {
				t.Error("delivered tiger still present")
			}
		}
	}
	if !next.Flush(8 * time.Second) {
		t.Fatal("flush second world")
	}
}

func TestMarlonDeclinesAndProtectsPets(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		a := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(a, 3412, 14, 15)
		e.char.Level, e.char.Charm = 90, 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.pets.Battle, e.pets.Ride = 0, -1
		pet0 := petFromFighter(enemyFighter(w, g.Battle.Enemies[307], 65, battle.EnemySlot(0)), e.char.ID)
		e.pets.Pets[0] = pet0
		pet0.HP, pet0.VariableAI = w.petMaxHP(pet0), 10000
		if w.marlonReady(e) {
			t.Error("no mercy skill")
		}
		pet0.Skills[0] = 626
		r := a.resident
		if !w.marlonReady(e) {
			t.Error("fixture not eligible")
			return
		}
		w.Rules.EncounterRate = 0
		if w.startMarlon(e) {
			t.Error("encounters disabled")
		}
		w.Rules.EncounterRate = 1
		roster := e.pets.Pets
		for i := range e.pets.Pets {
			if e.pets.Pets[i] == nil {
				e.pets.Pets[i] = &Pet{TempNo: 191}
			}
		}
		if w.startMarlon(e) {
			t.Error("full roster")
		}
		e.pets.Pets = roster
		e.char.HP = 1
		if w.startMarlon(e) {
			t.Error("low health")
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		old := *e.inv
		for w.freeBagSlots(e) > 1 {
			w.addItem(e.inv, w.newItem(g.Items[1959]))
		}
		if w.startMarlon(e) {
			t.Error("only one slot before bait")
		}
		w.addItem(e.inv, w.newItem(g.Items[1959]))
		if w.marlonReady(e) {
			t.Error("full inventory")
		}
		*e.inv = old
		slot := e.pets.free()
		pet := petFromFighter(enemyFighter(w, g.Battle.Enemies[539], 15, battle.EnemySlot(0)), e.char.ID)
		e.pets.Pets[slot] = pet
		if w.startMarlon(e) {
			t.Error("pre-existing tiger")
		}
		copyPet := *pet
		r.marlon = &marlonTrip{until: w.now().Add(time.Minute), caught: &copyPet}
		w.stepMarlon(e)
		if e.pets.Pets[slot] != pet || r.marlon != nil || pet.FreeName != "" {
			t.Error("replacement refused incorrectly")
		}
		if !r.nextMarlon.After(w.now()) {
			t.Error("missing cooldown")
		}
		for _, mode := range []string{"commission", "named", "standing", "battle", "ride", "away", "dead", "expired"} {
			*pet = copyPet
			e.pets.Battle, e.pets.Ride = 0, -1
			e.pets.Standby = 0
			r.marlon = &marlonTrip{until: w.now().Add(time.Minute), caught: pet}
			switch mode {
			case "commission":
				pet.CommissionID = 3
			case "named":
				pet.FreeName = "留着"
			case "standing":
				e.pets.Standby = 1 << slot
			case "battle":
				e.pets.Battle = slot
			case "ride":
				e.pets.Ride = slot
			case "away":
				pet.Away = true
			case "dead":
				pet.HP = 0
			case "expired":
				r.marlon.until = w.now()
			}
			before := e.pets.String()
			w.stepMarlon(e)
			if r.marlon != nil || before != e.pets.String() {
				t.Errorf("failed to protect %s", mode)
			}
		}
	})
}

func TestMarlonHealAndProgressBoundary(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		a := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(a, 200, 242, 940)
		e.char.Level, e.char.Charm = 90, 100
		e.char.Vital, e.char.Tgh, e.char.Str, e.char.Dex = 65, 50, 20, 45
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet := petFromFighter(enemyFighter(w, g.Battle.Enemies[307], 65, battle.EnemySlot(0)), e.char.ID)
		pet.HP, pet.VariableAI = w.petMaxHP(pet), 10000
		pet.Skills[0], pet.Skills[1] = 626, 602
		e.pets.Pets[0], e.pets.Battle, e.pets.Ride = pet, 0, -1
		// A pet removal callback inside the dialogue must not publish a
		// snapshot before the reward callback.
		w.saveAIActor(e)
		before := a.char.Pets
		result := e.captureResidentNPC()
		result.marlon = &entity{floor: 3412}
		e.pets.Pets[0] = nil
		w.petsChanged(e)
		if a.char.Pets != before {
			t.Error("published intermediate inventory")
		}
		e.residentNPC = nil
		w.saveProgress(e)
		if a.char.Pets == before {
			t.Error("save did not resume")
		}
		e.pets.Pets[0] = pet
		w.addItem(e.inv, w.newItem(g.Items[2456]))
		a.resident.marlon = &marlonTrip{until: w.now().Add(time.Minute)}
		tiger := enemyFighter(w, g.Battle.Enemies[539], 15, battle.EnemySlot(0))
		w.startBattleEncounter(e, []*battle.Fighter{tiger}, nil, nil, g.Battle.AreaAt(200, e.x, e.y))
		ft := e.fight
		player, partner := ft.b.F[ft.slot], ft.b.F[ft.slot+5]
		player.HP, partner.HP = player.MaxHP*3/4, partner.MaxHP*3/4
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Guard || ft.petCmd == nil || ft.petCmd.Skill != g.Battle.Skills[602] {
			t.Errorf("expected guard with group heal, got %v %v", ft.cmd, ft.petCmd)
		}
	})
}
