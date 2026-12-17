package world

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"testing"
	"time"
)

func TestResidentMarefiaKelWake(t *testing.T) {
	w, db, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 100, 365, 440)
		prepareSharedAssistResident(w, e)
		e.char.Level = 90
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.setEventDone(70)
		w.addItem(e.inv, w.newItem(g.Items[19624]))
		pet := w.petFromEnemy(g.Battle.Enemies[1479])
		pet.Owner, pet.Level, pet.LimitLevel = e.char.ID, 20, 20
		pet.HP = w.petMaxHP(pet)
		e.pets.Pets[2] = pet
		w.publishPets(e)
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		if !w.startResidentSharedAssist(e, mmKelFromCamp, "20 级看风景") {
			t.Error("failed to start")
			return
		}
		for i := 0; i < 4000 && p.resident.sharedAssist != nil; i++ {
			now = now.Add(200 * time.Millisecond)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			if p.resident.sharedAssist != nil && p.resident.sharedAssist.task.result().State == assistTaskCompleted {
				break
			}
			w.stepResidentSharedAssist(e)
		}
		if e.floor != 1200 || e.x != 48 || e.y != 37 || pet.LimitLevel != 20 || p.resident.sharedAssist == nil || p.resident.sharedAssist.task.result().State != assistTaskCompleted {
			t.Error("lost pre-dialogue landing", e.floor, e.x, e.y, pet.LimitLevel)
			return
		}
		w.removeAIActor(p)
	})
	if t.Failed() || !w.Flush(8*time.Second) {
		t.Fatal("landing save")
	}
	next := New(g, db, slog.Default(), 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := next.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	next.EnableAIResidentExpeditions()
	p := next.aiActors.profiles[aiCompanionProfiles]
	next.startAIResident(p)
	e := p.entity
	if e == nil || e.floor != 1200 || e.x != 48 || e.y != 37 || !next.hasItem(e, 19624) || !e.eventDone(70) {
		t.Fatal("landing lost")
	}
	m := e.pets.Pets[2]
	if m == nil || m.Owner != e.char.ID || m.Level != 20 || m.LimitLevel != 20 {
		t.Fatal("lost 20/20")
	}
	next.stepAIResident(e)
	if m.LimitLevel != 25 || m.Level != 20 || e.pets.Pets[2] != m || e.floor != 1200 {
		t.Fatal("wake did not finish Kel", e.floor, m.Level, m.LimitLevel, p.goal)
	}
	if !next.Flush(8 * time.Second) {
		t.Fatal("resume flush")
	}
	saved := New(g, db, slog.Default(), 1)
	defer close(saved.saves)
	defer saved.Flush(8 * time.Second)
	if err := saved.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	c := saved.aiActors.profiles[aiCompanionProfiles].char
	if q := parsePets(c.Pets).Pets[2]; c.Floor != 1200 || q == nil || q.Level != 20 || q.LimitLevel != 25 || q.TempNo != transPetRebel || q.Owner != c.ID {
		t.Fatal("lost resumed breakthrough")
	}
}

func TestResidentMarefiaKelCrowd(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 1200, 48, 37)
		prepareSharedAssistResident(w, e)
		m := w.petFromEnemy(g.Battle.Enemies[1479])
		m.Owner, m.Level, m.LimitLevel = e.char.ID, 20, 20
		m.HP = w.petMaxHP(m)
		e.pets.Pets[2] = m
		if w.resumeSceneryTalk(e) {
			t.Error("missing quest")
		}
		e.setEventDone(70)
		if w.resumeSceneryTalk(e) {
			t.Error("missing necklace")
		}
		w.addItem(e.inv, w.newItem(g.Items[19624]))
		m.Owner++
		if w.resumeSceneryTalk(e) {
			t.Error("foreign MM")
		}
		m.Owner--
		m.TempNo = transPetRebl2
		if w.resumeSceneryTalk(e) {
			t.Error("missing second generation quest")
		}
		unearned := *m
		e.pets.Pets[0] = &unearned
		m.TempNo = transPetRebel
		r := p.resident
		r.katanTalk.tries = sceneryTalkLimit
		var crowd []*entity
		for range 81 {
			crowd = append(crowd, w.putGround(1200, 48, 37, "gold", "", 0, &ground{gold: 1}))
		}
		w.stepAIResident(e)
		if r.kelTalk.pet != m || r.kelTalk.crowded != 1 || m.LimitLevel != 20 {
			t.Error("crowd missed", e.floor)
			return
		}
		other := *m
		e.pets.Pets[2] = &other
		if w.resumeSceneryTalk(e) || r.kelTalk.crowded != 1 {
			t.Error("swapped pet inherited the wait")
		}
		e.pets.Pets[2] = m
		for range sceneryCrowdLimit - 1 {
			w.stepAIResident(e)
		}
		if !p.nextStep.After(w.now()) || w.resumeSceneryTalk(e) || r.kelTalk.crowded != sceneryCrowdLimit || r.kelTalk.tries != 0 {
			t.Error("crowd budget")
			return
		}
		for _, o := range crowd {
			w.removeGround(o)
		}
		e.pets.Pets[2] = &other
		if w.resumeSceneryTalk(e) || other.LimitLevel != 20 {
			t.Error("wrong MM after crowd")
		}
		e.pets.Pets[2] = m
		if !w.resumeSceneryTalk(e) || m.LimitLevel != 25 || w.resumeSceneryTalk(e) || unearned.LimitLevel != 20 || r.katanTalk.tries != sceneryTalkLimit {
			t.Error("clearance or repeat", m.LimitLevel)
		}
	})
}

func TestResidentMarefiaKelDisplaced(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Floor, p.char.X, p.char.Y = 1200, 48, 37
		obstacle := w.putGround(1200, 48, 37, "pet", "", 0, &ground{pet: w.petFromEnemy(g.Battle.Enemies[1])})
		w.startAIResident(p)
		e := p.entity
		if e == nil || e.x == 48 && e.y == 37 {
			t.Error("expected alternate spawn")
			return
		}
		prepareSharedAssistResident(w, e)
		e.setEventDone(70)
		e.setEventDone(180)
		w.addItem(e.inv, w.newItem(g.Items[19624]))
		m := w.petFromEnemy(g.Battle.Enemies[1479])
		m.TempNo, m.Owner, m.Level, m.LimitLevel = transPetRebl2, e.char.ID, 20, 20
		m.HP = w.petMaxHP(m)
		e.pets.Pets[2] = m
		x, y := e.x, e.y
		if !w.resumeSceneryTalk(e) || e.x != x || e.y != y || m.LimitLevel != 20 {
			t.Error("did not wait for landing")
			return
		}
		w.removeGround(obstacle)
		for range 6 {
			e.stepTokens = StepBurst
			if !w.resumeSceneryTalk(e) || max(abs(e.x-x), abs(e.y-y)) != 1 || m.LimitLevel != 20 {
				t.Error("invalid step", x, y, e.x, e.y)
				return
			}
			x, y = e.x, e.y
			if x == 48 && y == 37 {
				break
			}
		}
		if x != 48 || y != 37 || !w.resumeSceneryTalk(e) || m.LimitLevel != 25 {
			t.Error("failed to return and talk", x, y, m.LimitLevel)
		}
	})
}

func TestResidentMarefiaKelHealthHints(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 1200, 48, 37)
		prepareSharedAssistResident(w, e)
		e.setEventDone(70)
		w.addItem(e.inv, w.newItem(g.Items[19624]))
		m := w.petFromEnemy(g.Battle.Enemies[1479])
		m.Owner, m.Level, m.LimitLevel = e.char.ID, 20, 20
		m.HP = w.petMaxHP(m) / 3
		e.pets.Pets[2] = m
		// At 33% HP, BOTH4 can be selected instead of EVENTRUN25.
		var seed uint64
		for rand.New(rand.NewPCG(2119, seed)).IntN(2) != 1 {
			seed++
		}
		for i := 1; i <= sceneryTalkLimit; i++ {
			w.rnd = rand.New(rand.NewPCG(2119, seed))
			if w.resumeSceneryTalk(e) != (i < sceneryTalkLimit) || m.LimitLevel != 20 || p.resident.kelTalk.tries != i {
				t.Error("injury hint", i, m.LimitLevel)
				return
			}
		}
		if w.resumeSceneryTalk(e) || p.resident.kelTalk.tries != sceneryTalkLimit {
			t.Error("unbounded retries")
		}
	})
}

func TestResidentMarefiaBlueHealthHints(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 21201, 60, 56)
		prepareSharedAssistResident(w, e)
		e.char.Level = 90
		e.setEventDone(4)
		e.setEventDone(70)
		w.addItem(e.inv, w.newItem(g.Items[19624]))
		m := w.petFromEnemy(g.Battle.Enemies[1479])
		m.Owner, m.Level, m.LimitLevel = e.char.ID, 45, 45
		m.HP = w.petMaxHP(m) / 3
		e.pets.Pets[2] = m
		// At 33% HP, BOTH4 can be selected instead of EVENTRUN15.
		var seed uint64
		for rand.New(rand.NewPCG(2119, seed)).IntN(2) != 1 {
			seed++
		}
		for i := 1; i <= sceneryTalkLimit; i++ {
			w.rnd = rand.New(rand.NewPCG(2119, seed))
			if w.resumeSceneryTalk(e) != (i < sceneryTalkLimit) || m.LimitLevel != 45 || p.resident.blueTalk.tries != i {
				t.Error("injury hint", i, m.LimitLevel)
				return
			}
		}
		if w.resumeSceneryTalk(e) || p.resident.blueTalk.tries != sceneryTalkLimit {
			t.Error("unbounded retries")
		}
	})
}

func TestResidentMarefiaKelDelayed(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 1200, 48, 37)
		prepareSharedAssistResident(w, e)
		m := w.petFromEnemy(g.Battle.Enemies[1479])
		m.Owner, m.Level, m.LimitLevel = e.char.ID, 20, 20
		m.HP = w.petMaxHP(m)
		second := *m
		second.TempNo = transPetRebl2
		e.pets.Pets[0], e.pets.Pets[2] = &second, m
		e.setEventDone(70)
		w.addItem(e.inv, w.newItem(g.Items[19624]))
		program := w.importedAssistRoutes[mmKelFromCamp].program
		var talk sceneryTalk
		var blocked []*entity
		for _, d := range MOVE {
			blocked = append(blocked, w.putGround(1200, e.x+d[0], e.y+d[1], "gold", "", 0, &ground{gold: 1}))
		}
		if _, raised, retry := w.trySceneryTalk(e, program, &talk); raised || !retry || talk.pet != m {
			t.Error("wrong deferred pet")
		}
		for _, o := range blocked {
			w.removeGround(o)
		}
		bag := e.inv
		e.inv = &inventory{}
		if _, raised, retry := w.trySceneryTalk(e, program, &talk); raised || retry || m.LimitLevel != 20 || second.LimitLevel != 20 {
			t.Error("continued without necklace")
		}
		e.inv = bag
		if _, raised, retry := w.trySceneryTalk(e, program, &talk); !raised || retry || m.LimitLevel != 25 || second.LimitLevel != 20 {
			t.Error("did not talk to selected pet")
		}
	})
}
