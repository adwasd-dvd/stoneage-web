package world

import (
	"log/slog"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentPetGear(t *testing.T) {
	w, db, g := setup(t)
	loadSealLibrary(t, w, true)
	en := petEnemy(t, g, 2)
	const bag = data.EquipSlots
	var dur, def int
	w.Do(func() {
		w.aiActors.nextTick = w.now().Add(time.Hour)
		a := w.aiActors.profiles[aiCompanionProfiles]
		a.suspended = false
		e := w.placeAIActor(a, 2000, 64, 58)
		e.char.Level, e.char.Points = 100, 0
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.inv = &inventory{}
		p := w.petFromEnemy(en)
		p.Level, p.Owner, p.VariableAI = 100, e.char.ID, 100
		e.pets = &petBag{Battle: 0, Ride: -1}
		e.pets.Pets[0] = p
		fin := w.newItem(g.Items[21161])
		e.inv[bag] = fin
		check := func(label string) {
			if w.prepareResidentPetGear(e) || p.Items != nil || e.inv[bag] != fin {
				t.Error(label)
			}
		}
		e.pets.Ride = 0
		check("mounted")
		e.pets.Ride = -1
		p.VariableAI = 99
		check("training")
		p.VariableAI = 100
		p.Level = g.Items[21161].Level - 1
		check("level")
		p.Level = 100
		fin.Crush = 3
		check("broken")
		fin.Crush = 0
		keep := w.residentProgramItems()
		if keep.ids[21161] || keep.names[g.Items[21161].Name] {
			t.Error("fin is reserved")
			return
		}
		keep.ids[21161] = true
		check("reserved")
		delete(keep.ids, 21161)
		a.resident.workLedger = &residentWorkLedger{Resume: &residentWorkResume{Bid: residentBid{Goal: "craft"}}}
		check("reserved for crafting")
		a.resident.workLedger = nil
		before, _ := w.petDerive(p)
		if !w.prepareAIResident(e) || p.item(6) != fin || e.inv[bag] != nil {
			t.Error("preparation did not equip fin", a.resident.review)
			return
		}
		after, _ := w.petDerive(p)
		if after.Def <= before.Def {
			t.Error("no stat gain")
		}
		p.setItem(0, w.newItem(g.Items[21154]))
		old := p.item(0)
		for i := bag; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(g.Items[21154])
		}
		head := w.newItem(g.Items[22552])
		head.Dur = 13
		e.inv[bag] = head
		if !w.prepareResidentPetGear(e) || p.item(0) != head || e.inv[bag] != old || w.prepareResidentPetGear(e) {
			t.Error("full bag upgrade or oscillation")
			return
		}
		stats, _ := w.petDerive(p)
		dur, def = head.Dur, stats.Def
		w.removeAIActor(a)
	})
	if t.Failed() {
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
	a := next.aiActors.profiles[aiCompanionProfiles]
	a.suspended = false
	e := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
	p := e.pets.Pets[0]
	stats, _ := next.petDerive(p)
	if p.item(0) == nil || p.item(0).ID != 22552 || p.item(0).Dur != dur || p.item(6) == nil || p.item(6).ID != 21161 || stats.Def != def || next.countItem(e, 22552) != 0 || next.countItem(e, 21154) != data.ItemSlots-bag {
		t.Fatal("gear or bag changed on reload")
	}
	m := next.petFromEnemy(g.Battle.Enemies[1479])
	m.Owner, m.Level, m.LimitLevel = e.char.ID, 79, 79
	e.pets.Pets[1], e.pets.Battle = m, 0
	for _, flag := range []int{4, 69, 70} {
		e.setEventDone(flag)
	}
	if reason := next.petBlessingAdvice(e); reason != "" {
		t.Fatal(reason)
	}
	for _, flag := range transNeedEvents {
		e.setEventDone(flag)
	}
	if next.residentBlessingCandidate(e, nil) != nil || next.checkBlessingPair(e, nil, true) == nil {
		t.Fatal("equipment gate")
	}
	e.inv[bag] = nil
	if next.prepareResidentPetGear(e) || p.item(6) == nil || p.item(0) == nil {
		t.Fatal("partial removal")
	}
	e.inv[bag+1] = nil
	if !next.prepareResidentPetGear(e) || !next.prepareResidentPetGear(e) || next.prepareResidentPetGear(e) || p.Items != nil || next.countItem(e, 22552) != 1 || next.countItem(e, 21161) != 1 {
		t.Fatal("transmigration preparation")
	}
}
