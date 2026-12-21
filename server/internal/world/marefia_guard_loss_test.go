package world

import (
	"log/slog"
	"strconv"
	"testing"
	"time"
)

// Change only the opening matchup. Both sides still issue commands and the
// battle engine decides the outcome, recovery, teleport and save.
func weakenBridgeTeam(e *entity) {
	for _, foe := range e.fight.b.F {
		if foe != nil && foe.Slot >= 10 {
			foe.Quick, foe.FixQuick = 900, 900
			foe.Atk, foe.FixAtk = 1000, 1000
			foe.MaxHP, foe.HP = 9000, 9000
		}
	}
	for _, slot := range []int{e.fight.slot, e.fight.slot + 5} {
		f := e.fight.b.F[slot]
		f.HP = 100
		f.Atk, f.FixAtk, f.Quick, f.FixQuick, f.Def, f.FixDef = 1, 1, 1, 1, 1, 1
	}
}

func TestResidentMarefiaBridgeLossReload(t *testing.T) {
	w, db, g := setup(t)
	loadSealLibrary(t, w, true)
	now := w.now()
	w.Do(func() {
		old := w.now
		defer func() { w.now = old }()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 100, 472, 298)
		p.resident.scriptExperience = make(map[string]residentScriptExperience)
		for i := range 24 {
			p.resident.scriptExperience[strconv.Itoa(i)] = residentScriptExperience{Useful: true, Until: now.Add(time.Hour)}
		}
		e.char.Level = 80
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 90, 65, 60, 40
		e.char.Charm = 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.pets = parsePets("")
		pet := petFromFighter(enemyFighter(w, g.Battle.Enemies[1], 80, 10), e.char.ID)
		pet.HP = w.petMaxHP(pet)
		pet.VariableAI = 10000
		e.pets.Pets[2], e.pets.Battle = pet, 2
		w.publishPets(e)
		n := katanBattle.guard(w, e, katanBattle.point)
		attempted := false
		if n == nil || !katanBattle.challenge(w, e, n, &attempted) {
			t.Error("bridge challenge did not start")
			return
		}
		weakenBridgeTeam(e)
		for turn := 0; turn < 80 && e.fight != nil; turn++ {
			room := e.fight.room
			w.aiBattleCommands(e)
			if e.fight != nil {
				w.tryResolve(room)
			}
		}
		if e.fight != nil || p.resident.defeats != 1 || e.char.HP != 1 {
			t.Error("expected native defeat", e.floor, e.char.HP, p.resident.defeats)
		}
	})
	if t.Failed() {
		return
	}
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush loss")
	}
	next := New(g, db, slog.Default(), 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	next.now = func() time.Time { return now }
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	p := next.aiActors.profiles[aiCompanionProfiles]
	if len(p.resident.scriptExperience) != 24 {
		t.Fatal("bridge hold consumed script learning capacity")
	}
	if p.char.HP != 1 {
		t.Fatal("battle loss missing at restart", p.char.HP)
	}
	// Even with full recovery and a different route, the guard should refuse.
	e := next.placeAIActor(p, 100, 472, 298)
	e.char.HP, e.char.MP = next.maxHPMP(e)
	e.pets.Battle = 2
	pet := e.pets.Pets[2]
	pet.HP = next.petMaxHP(pet)
	n := katanBattle.guard(next, e, katanBattle.point)
	if n == nil || !next.residentReadyForDangerRetry(e) {
		t.Fatal("missing guard or team")
	}
	now = now.Add(residentSharedAssistCooldown - time.Second)
	attempted := false
	if katanBattle.challenge(next, e, n, &attempted) || attempted || next.guardAttackRisk(e, n, "愿藏") == "" || next.sotBridgeCanPass(e) {
		t.Fatal("another route offered during cooldown")
	}
	if next.bridgeResting(&entity{}) {
		t.Fatal("human restricted")
	}
	if next.npcEnemyBattleIn(e, n) || e.fight != nil {
		t.Fatal("restart lost cooldown")
	}
	now = now.Add(time.Second)
	pet.HP = next.petMaxHP(pet) * 85 / 100
	if katanBattle.challenge(next, e, n, &attempted) || attempted || next.bridgeResting(e) {
		t.Fatal("unhealthy veteran or false loss")
	}
	pet.HP = next.petMaxHP(pet)

	if !next.sotBridgeCanPass(e) || next.guardAttackRisk(e, n, "愿藏") != "" {
		t.Fatal("healthy approaches still blocked")
	}
	if !katanBattle.challenge(next, e, n, &attempted) || e.fight == nil {
		t.Fatal("healthy team still refused after cooldown")
	}
}
