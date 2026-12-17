package world

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"sa/server/internal/battle"
)

func TestOrdinaryWildCatch(t *testing.T) {
	w, db, g := setup(t)
	w.Do(func() {
		w.rnd = rand.New(rand.NewPCG(1, 1))
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		a := w.aiActors.profiles[aiCompanionProfiles]
		seedWildCatchStarters(w, a)
		e := w.placeAIActor(a, fishingOutskirts, 118, 663)
		if e == nil {
			t.Error("could not place resident")
			return
		}
		e.char.Charm, e.char.Gold, e.char.Luck = 100, 0, 5
		before := e.pets.freeCount()
		area := g.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Error("missing fishing village encounter area")
			return
		}
		// Pick a native encounter with a level-one 乌力. Keep its rolled stats
		// and let the resident choose both turns, including the weakening hit.
		w.rnd = rand.New(rand.NewPCG(37, 11))
		w.startBattle(e, area)
		ft := e.fight
		if ft == nil {
			t.Error("missing encounter")
			return
		}
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Attack {
			t.Errorf("opening command %+v", ft.cmd)
			return
		}
		full := make(map[*battle.Fighter]bool)
		for _, f := range ft.b.F {
			if f.Alive() && f.Enemy() && f.HP == f.MaxHP {
				full[f] = true
			}
		}
		w.resolveTurn(ft.room)
		if e.fight != ft {
			t.Error("battle ended before capture")
			return
		}
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Capture || ft.petCmd == nil || ft.petCmd.Kind != battle.Guard {
			t.Errorf("expected capture and guard, got %+v and %+v", ft.cmd, ft.petCmd)
			return
		}
		target := ft.b.F[ft.cmd.Target]
		if !full[target] || !target.Alive() || target.HP >= target.MaxHP || target.Seed == nil || target.Seed.TempNo != 1 || target.Level != 1 {
			t.Error("expected a wounded level-one 乌力 from the opening group")
			return
		}
		w.resolveTurn(ft.room)
		p := a.resident.freshCapture
		if !target.Captured || e.fight != nil || e.pets.freeCount() != before-1 || p == nil || !slices.Contains(e.pets.Pets[:], p) || p.TempNo != target.Seed.TempNo || p.GetLevel != 1 || p.Owner != e.char.ID {
			t.Errorf("captured=%t battle active=%t free slots=%d fresh=%t", target.Captured, e.fight != nil, e.pets.freeCount(), p != nil)
			return
		}

		// Isolate eligibility after capture. Leveling and healing are fixture
		// changes. Keep the actual captured pet in its original slot.
		w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
		slot := slices.Index(e.pets.Pets[:], p)
		if p.HP*4 >= w.petMaxHP(p)*3 || w.residentBabyForPractice(e) == slot {
			t.Error("wounded capture should not start practice")
			return
		}
		p.HP = w.petMaxHP(p)
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if e.char.Level >= 15 || w.residentBabyForPractice(e) != slot || w.residentPetPracticeOffer(e) >= 0 {
			t.Errorf("level=%d candidate=%d slot=%d offer=%d", e.char.Level, w.residentBabyForPractice(e), slot, w.residentPetPracticeOffer(e))
			return
		}
		e.char.Level = 15
		e.char.HP, e.char.MP = w.maxHPMP(e)
		// With the original empty purse, gathering supplies outranks practice.
		// Change cash alone before letting the resident choose its own intent.
		poor := w.rankResidentActions(e, w.residentDecisionState(e))
		i := slices.IndexFunc(poor[:], func(b residentBid) bool { return b.Goal == "pet" })
		if poor[0].Goal != "forage" || i <= 0 || poor[0].Rate <= poor[i].Rate {
			t.Errorf("low cash: gold=%d winner=%s practice rank=%d", e.char.Gold, poor[0].Goal, i)
			return
		}
		e.char.Gold = 1000
		w.chooseResidentIntent(e)
		intent := a.resident.intent
		if intent.Goal != "pet" || intent.Ranking == nil || intent.Ranking[0].Goal != "pet" {
			t.Errorf("funded resident chose %q instead of practice", intent.Goal)
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		e.noenemy = 0
		for range 250 {
			now = now.Add(800 * time.Millisecond)
			a.pacedStep, a.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			// Let expired intents compete again while walking to an encounter.
			w.chooseResidentIntent(e)
			if !w.stepResidentSelectedSkill(e) || e.fight != nil {
				break
			}
		}
		if a.resident.practicePet != p || e.pets.Battle != slot {
			t.Errorf("slot=%d battle=%d practice=%t", slot, e.pets.Battle, a.resident.practicePet == p)
			return
		}
		next := e.fight
		if next == nil || next == ft || next.pet != slot || w.petAt(e, next.pet) != p || !next.b.F[next.slot+5].Alive() {
			t.Errorf("captured pet did not enter the next battle from slot %d (intent=%s, remaining=%v)", slot, a.resident.intent.Goal, a.resident.intent.Until.Sub(now))
			return
		}
		level, exp := p.Level, p.Exp
		for range 30 {
			if e.fight != next {
				break
			}
			w.aiBattleCommands(e)
			w.resolveTurn(next.room)
		}
		if e.fight != nil || w.petAt(e, slot) != p || p.Owner != e.char.ID {
			t.Errorf("practice battle active=%t captured pet retained=%t owner=%v want=%v", e.fight != nil, w.petAt(e, slot) == p, p.Owner, e.char.ID)
			return
		}
		if p.Level < level || p.Level == level && p.Exp <= exp {
			t.Errorf("no practice gain: level/exp %d/%d -> %d/%d", level, exp, p.Level, p.Exp)
		}
		// Wait for endMember to persist the result without forcing another save.
		if !w.Flush(8 * time.Second) {
			t.Error("practice save did not flush")
			return
		}
		nextWorld := New(g, db, w.log, 1)
		defer close(nextWorld.fam.saves)
		defer close(nextWorld.saves)
		// Placement queues another snapshot against the same test database.
		defer func() {
			if !nextWorld.Flush(8 * time.Second) {
				t.Error("reloaded resident save did not flush")
			}
		}()
		if err := nextWorld.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		profile := nextWorld.aiActors.profiles[aiCompanionProfiles]
		reloaded := nextWorld.placeAIActor(profile, profile.char.Floor, profile.char.X, profile.char.Y)
		if reloaded == nil || reloaded.char.ID != e.char.ID {
			t.Error("missing original resident after practice reload")
			return
		}
		got := nextWorld.petAt(reloaded, slot)
		if got == nil || got.Owner != p.Owner || got.TempNo != p.TempNo || got.EnemyID != p.EnemyID || got.GetLevel != p.GetLevel {
			t.Errorf("lost capture or changed provenance in slot %d after reload", slot)
			return
		}
		if got.Level != p.Level || got.Exp != p.Exp {
			t.Errorf("reloaded level/exp %d/%d, want %d/%d", got.Level, got.Exp, p.Level, p.Exp)
		}
		nextWorld.rnd = rand.New(rand.NewPCG(1, 1))
		nextWorld.EnableAIResidentExpeditions()
		nextWorld.Rules.ShareExp, nextWorld.Rules.EncounterRate = true, 1
		r := profile.resident
		if reloaded.pets.Battle != slot || r.practicePet != nil || got.HP*4 >= 3*nextWorld.petMaxHP(got) {
			t.Errorf("expected wounded fighter in slot %d without a live practice session", slot)
			return
		}
		// Let both saved deadlines expire so the persisted pet intent cannot
		// stand in for a new choice. Leave health and the roster untouched.
		at := nextWorld.now()
		for _, deadline := range []time.Time{r.intent.Until, r.nextIntent} {
			if deadline.After(at) {
				at = deadline
			}
		}
		nextWorld.now = func() time.Time { return at.Add(time.Second) }
		nextWorld.chooseResidentIntent(reloaded)
		if r.intent.Goal != "pet" || r.intent.Ranking == nil || r.intent.Ranking[0].Goal != "pet" || !r.intent.Until.After(at) {
			t.Errorf("expected a fresh practice decision, got %q", r.intent.Goal)
			return
		}
		offer := nextWorld.residentPetPracticeOffer(reloaded)
		alternate := nextWorld.petAt(reloaded, offer)
		if offer < 0 || offer == slot || alternate == nil || !nextWorld.stepResidentSelectedSkill(reloaded) ||
			r.practicePet != alternate || reloaded.pets.Battle != offer || nextWorld.petAt(reloaded, slot) != got {
			t.Errorf("capture slot=%d hp=%d/%d offer=%d fighter=%d", slot, got.HP, nextWorld.petMaxHP(got), offer, reloaded.pets.Battle)
			return
		}
		// Continue the selected practice until an actual encounter, allowing
		// the resident to reconsider expired decisions along the way.
		for step := 0; step < 250 && reloaded.fight == nil; step++ {
			at = at.Add(800 * time.Millisecond)
			profile.pacedStep, profile.nextStep = nextWorld.now().Add(residentStepGap), nextWorld.now().Add(residentStepGap)
			reloaded.stepTokens = 2
			nextWorld.chooseResidentIntent(reloaded)
			if !nextWorld.stepResidentSelectedSkill(reloaded) {
				break
			}
		}
		fight := reloaded.fight
		if fight == nil || fight.pet != offer || nextWorld.petAt(reloaded, fight.pet) != alternate || !fight.b.F[fight.slot+5].Alive() || r.practicePet != alternate {
			t.Errorf("alternate slot %d did not enter practice after reload (goal=%s, encounter=%t)", offer, r.intent.Goal, fight != nil)
			return
		}
		if nextWorld.petAt(reloaded, slot) != got || got.Owner != reloaded.char.ID || got.TempNo != p.TempNo || got.EnemyID != p.EnemyID {
			t.Errorf("lost captured pet from slot %d at alternate's encounter", slot)
			return
		}
		level, exp = alternate.Level, alternate.Exp
		for turn := 0; turn < 30 && reloaded.fight == fight; turn++ {
			nextWorld.aiBattleCommands(reloaded)
			nextWorld.resolveTurn(fight.room)
		}
		if reloaded.fight != nil || nextWorld.petAt(reloaded, offer) != alternate || alternate.Owner != reloaded.char.ID {
			t.Errorf("alternate practice did not settle with the same pet in slot %d", offer)
			return
		}
		if alternate.Level < level || alternate.Level == level && alternate.Exp <= exp {
			t.Errorf("no alternate practice gain: level/exp %d/%d -> %d/%d", level, exp, alternate.Level, alternate.Exp)
		}
		if nextWorld.petAt(reloaded, slot) != got || got.Owner != reloaded.char.ID || got.TempNo != p.TempNo || got.EnemyID != p.EnemyID || got.GetLevel != p.GetLevel {
			t.Errorf("lost capture or changed provenance in slot %d after alternate practice", slot)
		}

		// Follow ordinary resident actions through the trip back to the
		// clinic. Do not restore HP or select a trainee on the test's behalf.
		wounded := got.HP
		picked := -1
		pickedForPractice := false
		healed := false
		for step := 0; step < 2500; step++ {
			at = at.Add(time.Second)
			if ft := reloaded.fight; ft != nil {
				if ft.pet == slot {
					if !healed || nextWorld.petAt(reloaded, slot) != got ||
						got.Owner != reloaded.char.ID || got.TempNo != p.TempNo || got.EnemyID != p.EnemyID ||
						got.GetLevel != p.GetLevel || !ft.b.F[ft.slot+5].Alive() {
						t.Errorf("capture re-entered without verified recovery or identity in slot %d", slot)
					}
					// The ordinary picker runs before the resident action. A
					// matching battle slot alone does not establish a trial.
					t.Logf("re-entry step=%d floor=%d picked=%d practiceBefore=%t fighter=%d practiceAtEntry=%t", step, reloaded.floor, picked, pickedForPractice, ft.pet, r.practicePet == got)
					level, exp = got.Level, got.Exp
					for turn := 0; turn < 30 && reloaded.fight == ft; turn++ {
						nextWorld.aiBattleCommands(reloaded)
						nextWorld.resolveTurn(ft.room)
					}
					if reloaded.fight != nil || nextWorld.petAt(reloaded, slot) != got ||
						got.Owner != reloaded.char.ID || got.TempNo != p.TempNo || got.EnemyID != p.EnemyID || got.GetLevel != p.GetLevel {
						t.Errorf("re-entry did not settle with the same capture in slot %d", slot)
						return
					}
					if got.Level < level || got.Level == level && got.Exp <= exp {
						t.Errorf("no re-entry gain: level/exp %d/%d -> %d/%d", level, exp, got.Level, got.Exp)
					}
					t.Logf("re-entry level/exp %d/%d -> %d/%d hp=%d", level, exp, got.Level, got.Exp, got.HP)
					return
				}
				nextWorld.aiBattleCommands(reloaded)
				nextWorld.resolveTurn(ft.room)
				continue
			}
			floor, before := reloaded.floor, got.HP
			reloaded.stepTokens = StepBurst
			nextWorld.maintainAIActorMount(reloaded)
			nextWorld.improveResidentBattlePet(reloaded)
			picked = reloaded.pets.Battle
			pickedForPractice = r.practicePet == got
			nextWorld.stepAIResident(reloaded)
			if !healed && got.HP != wounded {
				if floor != fishingClinic || before != wounded || got.HP <= before ||
					got.HP != nextWorld.petMaxHP(got) || nextWorld.petAt(reloaded, slot) != got {
					t.Errorf("unexpected recovery on floor %d: %d -> %d", floor, before, got.HP)
					return
				}
				healed = true
				t.Logf("clinic step=%d hp=%d->%d", step, before, got.HP)
			}
		}
		t.Errorf("capture did not return to battle: healed=%t floor=%d fighter=%d", healed, reloaded.floor, reloaded.pets.Battle)
	})
	if n := w.Panics(); n != 0 {
		t.Fatalf("wild catch recovered %d world panics", n)
	}
}

// StarterPetBag uses its own random source. Re-roll only the initial
// roster before placement, keeping the native templates, slots and loyalty.
func seedWildCatchStarters(w *World, a *aiActorProfile) {
	bag := parsePets(a.char.Pets)
	bd := w.game.Battle
	rnd := rand.New(rand.NewPCG(1, 1))
	for i, p := range bag.Pets {
		if p == nil {
			continue
		}
		enemy := bd.Enemies[p.EnemyID]
		spec := battle.EnemySpec{Enemy: enemy, Temp: bd.Temps[enemy.TempNo], Level: p.Level}
		pet := petFromFighter(battle.NewEnemy(spec, battle.EnemySlot(i), bd.Skills, rnd), p.Owner)
		pet.VariableAI = p.VariableAI
		bag.Pets[i] = pet
	}
	a.char.Pets = bag.String()
}
