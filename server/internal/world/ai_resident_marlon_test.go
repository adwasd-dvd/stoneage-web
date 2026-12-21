package world

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/store"
)

func TestMarlonRoundTrip(t *testing.T)          { replayMarlon(t, "complete", true) }
func TestMarlonReloadBeforeHandIn(t *testing.T) { replayMarlon(t, "interrupt", true) }
func TestMarlonOrdinaryCapture(t *testing.T)    { replayMarlon(t, "complete", false) }
func TestMarlonRejectedReward(t *testing.T)     { replayMarlon(t, "reject", true) }
func TestMarlonFromHome(t *testing.T)           { replayMarlon(t, "home", false) }
func TestMarlonAfterFooba(t *testing.T)         { replayMarlon(t, "fooba", true) }
func replayMarlon(t *testing.T, mode string, mercy bool) {
	interrupt := mode == "interrupt" || mode == "reject"
	t.Helper()
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "marlon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Drive one clock. A live tick between save and reload would
	// let the resident start its next activity before the assertion.
	w := New(g, db, slog.Default(), 1)
	defer close(w.saves)
	defer w.Flush(8 * time.Second)
	func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.rnd = rand.New(rand.NewPCG(1283, 1))
		w.Rules.EncounterRate = 1
		a := w.aiActors.profiles[aiCompanionProfiles]
		floor, x, y := 3400, 63, 48
		if mode == "home" {
			floor, x, y = 2000, 65, 58
		}
		if mode == "fooba" {
			floor, x, y = 3305, 14, 15
		}
		e := w.placeAIActor(a, floor, x, y)
		e.char.Level, e.char.Charm, e.char.Gold = 90, 100, 3000
		e.char.Vital, e.char.Tgh, e.char.Str, e.char.Dex = 65, 50, 20, 45
		e.char.HP, e.char.MP = w.maxHPMP(e)
		// A level-one starter should not be sent across the island.
		if w.marlonReady(e) {
			t.Error("untrained starter qualified")
		}
		e.pets.Pets[0] = petFromFighter(enemyFighter(w, g.Battle.Enemies[307], 65, battle.EnemySlot(0)), e.char.ID)
		e.pets.Pets[0].HP = w.petMaxHP(e.pets.Pets[0])
		e.pets.Pets[0].VariableAI = 10000
		if mercy {
			e.pets.Pets[0].Skills[0] = 626
			e.pets.Pets[1] = petFromFighter(enemyFighter(w, g.Battle.Enemies[308], 60, battle.EnemySlot(0)), e.char.ID)
			e.pets.Pets[1].HP = w.petMaxHP(e.pets.Pets[1])
		} else {
			e.pets.Ride = -1
			e.pets.Pets[1] = nil
		}
		e.pets.Battle = 0
		now := w.now()
		w.now = func() time.Time { return now }
		r := a.resident
		if mode == "home" {
			r.circuit = &fishingCircuit
			e.char.Gold = 50000
			fillMarlonRoster(w, e, 2)
			// This outing begins just after the usual village supply check.
			r.nextGearSupply, r.nextEnergySupply = now.Add(time.Minute), now.Add(time.Minute)
			// The local shell quest and the adult rite take precedence at home.
			for _, plan := range residentActivities {
				if plan.ID == "hero-shell" || plan.ID == "adult-rite" {
					e.setEventDone(plan.Event)
				}
			}
		} else if mode == "fooba" {
			path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
			if path == "" {
				t.Skip("set script library")
			}
			if _, err := w.LoadAIResidentScripts(path); err != nil {
				t.Fatal(err)
			}
			prepareFoobaReturn(t, w, e, &now)
			now = now.Add(4 * time.Minute)
			if _, ok := w.planMarlonDeparture(e); ok {
				t.Error("no ticket")
			}
			w.addItem(e.inv, w.newItem(g.Items[13046]))
			if k := w.questKnowledgeFor(e, marlonFlightID); k == nil || k.Phase == "unconfirmed" || !strings.Contains(k.Next, "宠物空位") {
				t.Errorf("departure %+v", k)
			}
		} else if !w.marlonReady(e) {
			t.Errorf("not ready: atk=%d loy=%d slots=%d free=%d hp=%d", w.stats(e).Atk, w.petLoyalty(e, e.pets.Pets[0]), e.pets.freeCount(), w.freeBagSlots(e), e.char.HP)
			return
		}
		runMarlonTrip(t, w, e, &now, mode, mercy)
	}()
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
	if mode == "fooba" {
		checkFoobaReturn(t, next, e)
	}
	if mode == "home" && len(e.pets.Pool) != 2 {
		t.Error("lost deposits after reload")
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
			t.Errorf("reload floor=%d grapes=%d bait=%v", e.floor, grapes, next.hasItem(e, 2456))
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
		e.char.Str = 80
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if w.marlonReady(e) {
			t.Error("high attack without mercy skill")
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
		for _, mode := range []string{"commission", "named", "standing", "battle", "ride", "away", "dead", "equipment", "expired"} {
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
			case "equipment":
				pet.Items = []*Item{{ID: 1959}}
			case "dead":
				pet.HP = 0
			case "expired":
				r.marlon.until = w.now()
			}
			if k := w.residentSouthKnowledge(e); k != nil && k.Phase == "return" {
				t.Errorf("unsafe return advice: %s", mode)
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
		for _, mode := range []string{"low health", "limit", "pet at risk"} {
			player.HP, partner.HP = player.MaxHP, partner.MaxHP
			ft.babyCaptureAttempts = 0
			ft.cmd, ft.petCmd = nil, nil
			switch mode {
			case "low health":
				player.HP = player.MaxHP * 49 / 100
			case "limit":
				ft.babyCaptureAttempts = 4
			case "pet at risk":
				partner.HP = 1
			}
			w.aiBattleCommands(e)
			if ft.cmd == nil || ft.cmd.Kind != battle.Escape || ft.petCmd == nil || ft.petCmd.Kind == battle.Attack {
				t.Errorf("%s: %v %v", mode, ft.cmd, ft.petCmd)
			}
		}
	})
}

func prepareFoobaReturn(t *testing.T, w *World, e *entity, now *time.Time) {
	t.Helper()
	for _, id := range []int{2449, 2447, 2481, 2484, 2414, 1206, 2427, 2489} {
		w.addItem(e.inv, w.newItem(w.game.Items[id]))
	}
	for _, id := range []int{1, 6, 7, 8, 18, 19, 20, 21, 22} {
		e.setEventDone(id)
	}
	e.char.Gold = 68000
	w.itemsChanged(e)
	runFoobaFather(t, w, e, now)
	if countItem(e, 1264) != 1 || w.hasItem(e, 2449) {
		t.Error("not rewarded for antidote")
	}
}

func checkFoobaReturn(t *testing.T, w *World, e *entity) {
	t.Helper()
	for _, id := range []int{1264, 2447, 2481, 2484, 2414, 1206, 2427, 2489} {
		if countItem(e, id) != 1 {
			t.Errorf("lost %d", id)
		}
	}
	if w.hasItem(e, 13046) || w.hasItem(e, 13066) || e.char.Gold != 68000 || len(e.pets.Pool) != 0 {
		t.Errorf("unexpected fare or storage gold=%d", e.char.Gold)
	}
}

func runMarlonTrip(t *testing.T, w *World, e *entity, now *time.Time, mode string, mercy bool) {
	t.Helper()
	a := e.aiActor
	r := a.resident
	interrupt := mode == "interrupt" || mode == "reject"
	ranking := w.rankResidentActions(e, w.residentDecisionState(e))
	// Jan now shares this starting village and outranks a new Marlon
	// request. Check that choice before replaying the next eligible errand.
	if mode != "home" && mode != "fooba" {
		if _, rate := w.residentJan(e); rate > 4 {
			if ranking[0].Quest != janID {
				t.Errorf("expected Jan before Marlon, got %s", ranking[0].Quest)
				return
			}
			e.setEventDone(21)
			ranking = w.rankResidentActions(e, w.residentDecisionState(e))
		}
	}
	if ranking[0].Quest != marlonQuest {
		t.Errorf("unexpected choice %v", ranking[:3])
		return
	}
	checkPrep := func() {
		if k := w.actorObservation(e).QuestKnowledge; k == nil || k.Quest != "马伦的红虎" || k.Phase != "prepare" || k.Next == "" {
			t.Errorf("missing tiger preparation %+v", k)
		}
	}
	previous := r.intent
	r.intent = residentIntent{Goal: "quest", Until: w.now().Add(time.Minute), Ranking: ranking}
	checkPrep()
	r.intent = previous
	var seen, gotBait, fought, caught bool
	attempts := 0
	for i := 0; i < 2390; i++ {
		*now = now.Add(300 * time.Millisecond)
		e.stepTokens = 2
		if e.fight != nil {
			fought = true
			ft := e.fight
			w.aiBattleCommands(e)
			if !mercy && w.marlonEnemy(e) >= 0 {
				foe := ft.b.F[w.marlonEnemy(e)]
				if ft.cmd.Kind == battle.Attack && (ft.b.EstimateNormalHit(ft.b.F[ft.slot], foe)*2 >= foe.HP || ft.petCmd == nil || ft.petCmd.Kind != battle.Guard) {
					t.Error("unsafe weakening")
				}
			}
			if ft.cmd != nil && ft.cmd.Kind == battle.Capture {
				attempts++
				if ft.b.F[ft.cmd.Target].Seed.TempNo != 524 {
					t.Error("off-target capture")
				}
			}
			w.resolveTurn(ft.room)
		} else {
			w.maintainAIActorMount(e)
			w.improveResidentBattlePet(e)
			w.stepAIResident(e)
		}
		if r.marlonPrep != nil {
			checkPrep()
			continue
		}
		if !seen && r.marlon == nil {
			if mode != "home" && i == 10 || i >= 500 {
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
		if !caught && r.marlon.caught != nil {
			if r.marlon.until.Sub(*now) != marlonTravelTime {
				t.Error("missing independent return window")
			}
		}
		if !caught && r.marlon.caught != nil && mode == "home" {
			trip := r.marlon
			deadline := trip.until
			maxHP, _ := w.maxHPMP(e)
			e.char.HP = maxHP * 62 / 100
			w.addItem(e.inv, w.newItem(w.game.Items[1500]))
			w.stepMarlon(e)
			if r.marlon != trip || e.char.HP <= maxHP*62/100 || trip.until != deadline {
				t.Error("lost catch during field care")
				return
			}
		}
		if !seen || !caught && r.marlon.caught != nil {
			if k := w.actorObservation(e).QuestKnowledge; k == nil || k.Quest != "马伦的红虎" || k.Next == "" || r.marlon.caught != nil && k.Phase != "return" {
				t.Errorf("missing tiger advice %+v", k)
			}
		}
		seen = true
		gotBait = gotBait || w.hasItem(e, 2456)
		caught = caught || r.marlon.caught != nil
		if interrupt && caught && e.floor == 3412 {
			if mode == "reject" {
				n := w.residentActivityNPC(activities.Route{Floor: 3412, At: activities.Point{15, 15}, Action: "exchange", NPC: "jaruga/event/kikukuev"})
				if n == nil {
					t.Fatal("missing Marlon")
				}
				if chebyshev(e, n) > 1 {
					continue
				}
				// Simulate a changed reward without touching shared game data.
				def := *n.npc
				def.Arg = strings.Replace(def.Arg, "2451,2452,2453,2454", "2454,2453,2452,2451", 1)
				if def.Arg == n.npc.Arg {
					t.Fatal("missing reward list")
				}
				n.npc = &def
				pet := r.marlon.caught
				w.stepMarlon(e)
				if r.marlon != nil || a.goal != "对话未完成，暂停重试" || pet.FreeName != "" {
					t.Errorf("rejected hand-in: %s, temporary name=%q", a.goal, pet.FreeName)
				}
				return // rely on the dialogue's own save
			}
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
}

func TestMarlonBoundedHunt(t *testing.T) {
	now := time.Unix(1800000000, 0)
	trip := &marlonTrip{until: now.Add(time.Second)}
	trip.enterHabitat(now)
	trip.enterHabitat(now.Add(time.Minute))
	if !trip.hunting || !trip.until.Equal(now.Add(marlonHuntTime)) {
		t.Fatal("hunt deadline must start once")
	}
	expired := &marlonTrip{until: now}
	expired.enterHabitat(now)
	if expired.hunting || expired.until.After(now) {
		t.Fatal("revived expired trip")
	}
	w, _, _ := setup(t)
	w.Do(func() {
		p, e := goalSegmentResident(t, w, fishingVillage, 106, 79)
		now = trip.until
		w.now = func() time.Time { return now }
		p.resident.marlon = trip
		w.stepMarlon(e)
		if p.resident.marlon != nil || p.resident.nextMarlon.Before(now.Add(2*time.Hour)) {
			t.Error("missing backoff")
		}
	})
}
