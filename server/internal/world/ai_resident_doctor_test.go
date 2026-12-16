package world

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestResidentDoctor(t *testing.T) {
	for _, mode := range []string{"journey", "ticket", "budget", "guards", "complete", "reload", "wrong-reward"} {
		t.Run(mode, func(t *testing.T) { replayResidentDoctor(t, mode) })
	}
}
func replayResidentDoctor(t *testing.T, mode string) {
	g := testWorldGame(t)
	if mode == "journey" || mode == "guards" || mode == "ticket" || mode == "budget" {
		if os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA") == "" || os.Getenv("STONEAGE_SCRIPT_TEST_DATA") == "" {
			t.Skip("requires fishing pack and original script library")
		}
		var err error
		g, err = data.Load(os.Getenv("STONEAGE_TEST_DATA"))
		if err != nil {
			t.Fatal(err)
		}
		if err = g.ApplyFishingArea(os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")); err != nil {
			t.Fatal(err)
		}
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "doctor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(g, db, slog.Default(), 1)
	defer close(w.saves)
	defer w.Flush(8 * time.Second)
	func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 11006, 11, 12)
		r := e.aiActor.resident
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0.000001
		w.Rules.ShareExp = true
		e.char.Level, e.char.Charm = 120, 100
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 350, 100, 200, 100
		if mode == "journey" || mode == "guards" || mode == "ticket" || mode == "budget" {
			if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
				t.Fatal(err)
			}
			e.char.Gold = 19500
			if mode == "ticket" {
				e.char.Gold = 12000
				w.addItem(e.inv, w.newItem(g.Items[13071]))
			}

			if mode == "guards" {
				e.char.Gold = 4000
				w.addItem(e.inv, w.newItem(g.Items[13062]))
			}
			w.itemsChanged(e)
			w.Rules.DropRate = .000001
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if w.startResidentDoctor(e) {
			t.Error("missing first assignment")
			return
		}
		e.setEventDone(15)
		old := petFromFighter(enemyFighter(w, enemyOfTemp(t, g, 191), 31, 15), e.char.ID)
		other := PetSlots - 1
		if e.pets.Pets[other] != nil || e.pets.freeCount() < 2 {
			t.Fatal("need two free slots")
		}
		e.pets.Pets[other] = old
		dispatch := func() bool {
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(r.intent)
			if bid.Quest != doctorQuest || !w.runResidentScoredAction(e, bid) {
				t.Errorf("floor %d bid %s/%s doctor %v now16 %t", e.floor, bid.Goal, bid.Quest, w.residentDoctorChoice(e), e.eventNow(16))
				return false
			}
			return true
		}
		if !dispatch() || !e.eventNow(16) {
			t.Error("request")
			return
		}
		first := e.pets.free()
		if w.startResidentDoctor(e) || !e.eventNow(16) {
			t.Error("reopened active assignment")
			return
		}
		if mode == "budget" {
			if r.doctorOut == nil {
				t.Fatal("missing initial plan")
			}
			e.char.Gold = w.residentProtectedGold(e) + 13499
			gold := e.char.Gold
			if !w.stepDoctorOutbound(e) || r.doctorOut != nil || e.floor != 11006 || e.char.Gold != gold || e.assistTask != nil {
				t.Fatal("spent protected money")
			}
			e.char.Gold = 19500
			if w.startResidentDoctor(e) {
				t.Fatal("ignored cooldown")
			}
			now = now.Add(21 * time.Minute)
			e.noenemy = 100
			if w.startResidentDoctor(e) {
				t.Fatal("departed with repellent")
			}
			e.noenemy = 0
			if !w.startResidentDoctor(e) || r.doctorOut == nil || r.doctorOut.leg != 0 {
				t.Fatal("failed to resume at Haru")
			}
			w.releaseResidentSharedAssist(e.aiActor)
			w.placeOnFloor(e, 2000, 65, 58, 0)
			if !w.startResidentDoctor(e) || r.doctorOut == nil || r.doctorOut.leg != len(doctorExitTrail) {
				t.Fatal("failed to resume at fishing village")
			}
			e.noenemy = 100
			if !w.stepDoctorOutbound(e) || r.doctorOut != nil || e.char.Gold != 19500 || w.hasItem(e, 13062) {
				t.Fatal("bought tickets despite blocked hunt")
			}
			e.noenemy = 0
			w.saveAIActor(e)
			return
		}
		if mode == "journey" || mode == "ticket" {
			w.EnableResidentPetSwap()
			for i := 0; i < 3000 && r.doctorOut != nil; i++ {
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.stepAIActors(now, true, false, false)
				w.tickConfiguredFieldRecovery()
				w.tickPlayerAssistTasks()
			}
			t.Log("departure", e.floor, e.x, e.y, e.char.Gold, w.countItem(e, 13062), r.doctorOut)
			if e.floor != 3300 || r.doctorOut != nil || e.char.Gold != 10000 || w.countItem(e, 13062) != 1 || w.hasItem(e, 13051) || w.hasItem(e, 13071) {
				t.Fatal("departure failed")
			}
		} else {
			// Isolate the two village departures from the inter-island journey.
			w.placeOnFloor(e, 3300, 43, 66, 0)
			now = now.Add(time.Hour)
			e.pets.Pets[first], e.pets.Pets[other] = old, nil
			if w.startResidentDoctor(e) {
				t.Fatal("old pet ahead of vacancy")
			}
			old.EventPet = true
			if w.residentDoctorChoice(e).value <= 0 {
				t.Fatal("native condition excludes event-only pets")
			}
			old.EventPet = false
			e.pets.Pets[other], e.pets.Pets[first] = old, nil
			if !dispatch() {
				return
			}
		}
		task := e.assistTask
		if task == nil || task.capture == nil || !task.capture.doctor {
			t.Error("missing doctor capture")
			return
		}
		if mode == "ticket" {
			return
		}
		for range 1500 {
			if task.state != "running" || !task.capture.startedAt.IsZero() {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			if mode == "journey" {
				w.stepAIActors(now, true, false, false)
				w.tickConfiguredFieldRecovery()
				w.tickPlayerAssistTasks()
			} else {
				w.advanceAssistTask(e, task)
			}
		}
		area := g.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || area.Index != 150 || task.capture.startedAt.IsZero() {
			t.Errorf("approach %v at %d %d %d", task.result(), e.floor, e.x, e.y)
			return
		}
		for seed := uint64(1); seed <= 10000 && r.doctorPet == nil; seed++ {
			specs := battle.PickEnemies(g.Battle, area, rand.New(rand.NewPCG(seed, 17)), w.encounterCharacter(e))
			baby := false
			for _, s := range specs {
				if s.Temp.TempNo == 191 && s.Level == 1 {
					baby = true
				}
			}
			if !baby {
				continue
			}
			w.rnd = rand.New(rand.NewPCG(seed, 17))
			now = now.Add(11 * time.Second)
			w.advanceAssistTask(e, task)
			for round := 0; e.fight != nil; round++ {
				if round >= 100 {
					t.Error("battle stalled")
					return
				}
				ft := e.fight
				w.aiBattleCommands(e)
				w.tryResolve(ft.room)
			}
			if task.state != "running" {
				break
			}
		}
		p := r.doctorPet
		for _, other := range e.pets.Pets {
			if other != nil && other.TempNo == 191 && other != p && other != old {
				t.Errorf("unexpected second catch level %d enemy %d", other.Level, other.EnemyID)
			}
		}
		if !doctorRecruit(e, p) || p.Level != 1 || w.residentPetPracticeTarget(e, p) != 30 {
			t.Errorf("capture failed %v bound=%t", task.result(), p != nil)
			return
		}
		now = now.Add(time.Second)
		w.advanceAssistTask(e, task)
		w.stepResidentSharedAssist(e)
		slot := -1
		for i, v := range e.pets.Pets {
			if v == p {
				slot = i
			}
		}
		if slot < 0 || !w.residentPetSaleProtected(e, slot) {
			t.Error("unprotected")
			return
		}
		if mode == "guards" {
			if e.floor != 200 || r.doctorTraining != nil || w.doctorFeather(e) < 0 || e.char.Gold != 4000 || w.startResidentDoctor(e) {
				t.Fatal("spent the treatment reserve")
			}
			e.char.Gold = 10000
			if !w.startResidentDoctor(e) {
				t.Fatal("did not start after funding")
			}
			copy := *p
			e.pets.Pets[slot] = &copy
			if !w.stepDoctorTraining(e) || r.doctorTraining != nil || e.char.Gold != 10000 || e.pets.Pets[slot] != &copy {
				t.Fatal("bought supplies after replacement")
			}
			e.pets.Pets[slot] = p
			w.placeOnFloor(e, 10001, 35, 10, 0)
			if !w.requestPetState(e, slot, "battle") {
				t.Fatal("practice battle slot")
			}
			r.doctorTraining = &doctorTraining{pet: p, slot: slot, leg: 7, level: p.Level, exp: p.Exp, dry: 7, atCamp: true, until: now.Add(time.Hour)}
			if !w.doctorAtCamp(e, g.Battle.AreaAt(e.floor, e.x, e.y)) {
				t.Fatal("missing camp")
			}
			if !w.stepDoctorTraining(e) || r.doctorTraining != nil || e.fight != nil || e.pets.Battle == slot || e.pets.Pets[slot] != p {
				t.Fatal("stalled practice continued")
			}
			return
		}
		if mode == "journey" {
			if r.doctorTraining == nil {
				t.Fatal("capture did not hand off to practice")
			}
			w.EnableResidentPetSwap()
			fights, camps := 0, 0
			for range 20000 {
				now = now.Add(time.Second)
				e.stepTokens = 2
				ft := e.fight
				if d := r.doctorTraining; d != nil && d.atCamp {
					if ft != nil && ft.pet != slot {
						t.Fatal("substituted trainee")
					}
					if ft == nil && p.Level >= doctorTrail[d.leg].level && camps < 3 && p.Level >= []int{20, 25, 30}[camps] {
						camps++
						t.Log("camp", e.floor, fights, p.Level, p.Exp, w.countItem(e, 1501))
					}
				}
				if ft == nil && r.sharedAssist == nil && r.doctorTraining == nil {
					break
				}
				w.stepAIActors(now, true, false, false)
				w.tickConfiguredFieldRecovery()
				w.tickPlayerAssistTasks()
				if ft != nil && e.fight == nil {
					fights++
				}
			}
			t.Log("journey", e.floor, e.x, e.y, e.char.Gold, fights, p.Level, p.Exp, p.HP, w.countItem(e, 1501), e.aiActor.goal)
			if p.Level < 30 || e.floor != 11006 || (e.char.Gold != 6000 && e.char.Gold != 2000) || camps != 3 || fights == 0 || !e.eventDone(16) || e.pets.Pets[other] != old || r.doctorPet != nil {
				t.Error("journey incomplete")
				return
			}
			w.saveAIActor(e)
			return
		} else {
			// Training and the return journey are separately replayed.
			w.placeOnFloor(e, 11006, 11, 12, 0)
			now = now.Add(time.Hour)
			if w.startResidentDoctor(e) {
				t.Error("too young")
				return
			}
			p.Level = 16
			if w.residentBabyForPractice(e) != slot {
				t.Error("practice stopped at level 16")
				return
			}
			p.Level = 30
		}
		w.renamePet(e, slot, "保留")
		if p.FreeName != "保留" || w.startResidentDoctor(e) || e.eventDone(16) || e.pets.Pets[slot] != p || e.pets.Pets[other] != old {
			t.Fatal("accepted renamed recruit")
		}
		w.renamePet(e, slot, "")
		clone := *p
		e.pets.Pets[slot] = &clone
		if w.startResidentDoctor(e) || e.eventDone(16) {
			t.Error("substitution")
			return
		}
		e.pets.Pets[slot] = p
		if slot != first || e.pets.Pets[other] != old {
			t.Fatal("old pet changed during recruitment")
		}
		e.pets.Pets[slot], e.pets.Pets[other] = old, p
		if w.startResidentDoctor(e) || e.eventDone(16) {
			t.Error("older pet selected")
			return
		}
		e.pets.Pets[slot], e.pets.Pets[other] = p, old
		// A one-for-one exchange must work even with no spare slot.
		for i, v := range e.pets.Pets {
			if v == nil {
				e.pets.Pets[i] = petFromFighter(enemyFighter(w, enemyOfTemp(t, g, 74), 10, 15), e.char.ID)
			}
		}
		if mode == "reload" {
			w.saveAIActor(e)
			return
		}
		if mode == "wrong-reward" {
			n := w.doctorNPC()
			def := *n.npc
			def.Arg = strings.Replace(def.Arg, "GetPet:95", "GetPet:96", 1)
			if def.Arg == n.npc.Arg {
				t.Fatal("reward fixture unchanged")
			}
			n.npc = &def
			if w.startResidentDoctor(e) || e.eventDone(16) || e.pets.Pets[slot] != p {
				t.Error("accepted different reward")
			}
			return
		}
		if !dispatch() {
			return
		}
		if !e.eventDone(16) || e.eventNow(16) || r.doctorPet != nil || e.pets.Pets[other] != old || e.pets.Pets[slot] == nil || e.pets.Pets[slot].EnemyID != 95 {
			t.Error("wrong hand-in")
		}
		w.saveAIActor(e)
	}()
	if t.Failed() || mode == "ticket" || mode == "guards" || mode == "wrong-reward" {
		return
	}
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	next := New(g, db, slog.Default(), 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	next.EnableAIResidentExpeditions()
	profile := next.aiActors.profiles[aiCompanionProfiles]
	e := next.placeAIActor(profile, profile.char.Floor, profile.char.X, profile.char.Y)
	if mode == "budget" {
		if _, err := next.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
			t.Fatal(err)
		}
		next.Rules.ShareExp = true
		next.Rules.EncounterRate = 0.000001
		if e.floor != 2000 || !e.eventNow(16) || e.eventDone(16) || e.char.Gold != 19500 || e.aiActor.resident.doctorOut != nil || !next.startResidentDoctor(e) || e.aiActor.resident.doctorOut == nil || e.aiActor.resident.doctorOut.leg != len(doctorExitTrail) {
			t.Fatalf("lost pending departure after reload at %d (%d,%d), event %t, gold %d", e.floor, e.x, e.y, e.eventNow(16), e.char.Gold)
		}
		return
	}
	if (mode != "journey" && e.pets.freeCount() != 0) || e.floor != 11006 || e.aiActor.resident.doctorPet != nil || next.startResidentDoctor(e) {
		t.Fatal("unauthorized restart")
	}
	count, rewards := 0, 0
	if pet := e.pets.Pets[PetSlots-1]; pet == nil || pet.TempNo != 191 || pet.Level != 31 {
		t.Fatal("older pet lost after reload")
	}
	for _, p := range e.pets.Pets {
		if p != nil {
			if p.TempNo == 191 {
				count++
			}
			if p.EnemyID == 95 {
				rewards++
			}
		}
	}
	done := mode == "complete" || mode == "journey"
	if e.eventDone(16) != done || e.eventNow(16) == done || count != 2-boolInt(done) || rewards != boolInt(done) {
		t.Errorf("reload done=%t target=%d reward=%d", e.eventDone(16), count, rewards)
	}
}
