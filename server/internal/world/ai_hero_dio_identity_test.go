package world

import (
	"log/slog"
	"testing"
	"time"
)

func TestHeroDioIdentity(t *testing.T) {
	_, db, g := setup(t)
	load := func() (*World, *entity) {
		w := New(g, db, slog.Default(), 1)
		t.Cleanup(func() { w.Flush(8 * time.Second); close(w.fam.saves); close(w.saves) })
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		if p.char.Floor == 0 {
			return w, w.placeAIActor(p, 5537, 4, 6)
		}
		return w, w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
	}
	w, e := load()
	plan, _ := playerAssistPlan("quest:hero-water-stone")
	e.char.Level = 80
	e.setEventNow(64)
	e.setEventDone(55)
	e.inv = &inventory{}
	e.pets = parsePets("")
	w.addItem(e.inv, w.newItem(g.Items[18554]))
	for _, at := range [][3]int{{5537, 4, 6}, {5538, 7, 10}} {
		w.placeOnFloor(e, at[0], at[1], at[2], 0)
		e.aiActor.resident.nextPetQuest = time.Time{}
		s, ok := w.nativeActivityStep(e, plan)
		if !ok || s.Blocked != "" {
			t.Fatal(s.Blocked, s.Target.NPC)
		}
		n := w.residentActivityNPC(s.Target)
		if n == nil {
			t.Fatal("missing NPC", s.Target.NPC)
		}

		if !w.executeResidentActivity(e, plan, s) {
			t.Fatal("failed", s.Target.NPC)
		}
	}
	_, pet := activityPracticePet(e, heroDioEnemy)
	if pet == nil || !e.eventNow(56) {
		t.Fatal("no Dio", e.char.NowEvents, e.char.EndEvents)
	}
	if pet.Level != 1 || pet.EventPet || !residentHeroRecruit(e, pet) || pet.NameKey == nil || *pet.NameKey != 0 {
		t.Fatal("incorrect original recipient or name lock")
	}
	shop := w.residentPetStorageClerkAt(e, 1003)
	if shop == nil {
		t.Fatal("missing pet shop")
	}
	e.char.Gold = 10000
	w.petPool(e, shop, 0)
	if len(e.pets.Pool) != 1 || e.char.Gold != 10000-petPoolCost(e) {
		t.Fatal("deposit failed")
	}
	w.saveAIActor(e)
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	w, e = load()
	shop = w.residentPetStorageClerkAt(e, 1003)
	if shop == nil {
		t.Fatal("missing pet shop")
	}
	w.petDraw(e, shop, 0)
	slot, pet := activityPracticePet(e, heroDioEnemy)
	if !residentHeroRecruit(e, pet) || !w.petInfo(e, slot).CanRename {
		t.Fatal("lost recruit or name permission")
	}
	// Isolate identity and settlement; the full training replay covers XP.
	pet.Level = 30
	w.addItem(e.inv, w.newItem(g.Items[2478]))
	w.placeOnFloor(e, 5537, 4, 6, 0)
	step, ok := w.nativeActivityStep(e, plan)
	if !ok || step.Blocked != "" || residentActivityHandIn(e, plan, step) != pet {
		t.Fatal("original recruit not selected")
	}
	checkRefusal := func(why string) {
		t.Helper()
		before := e.pets.String()
		if residentActivityHandIn(e, plan, step) != nil {
			t.Fatal("selected", why)
		}
		e.aiActor.resident.nextPetQuest = time.Time{}
		w.executeResidentActivity(e, plan, step)
		if before != e.pets.String() || w.countItem(e, 2478) != 1 || w.countItem(e, 18554) != 1 || w.hasItem(e, 18557) || e.eventDone(56) || !e.eventNow(56) {
			t.Fatal("changed assets", why)
		}
	}
	old := w.petFromEnemy(g.Battle.Enemies[heroDioEnemy])
	old.Level = 30
	idx := w.addPet(e, old)
	checkRefusal("duplicate")
	e.pets.Pets[idx] = nil
	e.pets.Pets[slot] = old
	checkRefusal("legacy")
	old.Owner = e.char.ID
	checkRefusal("same owner without recruitment")
	other := parsePets("")
	giveTradePets(other, e.char.ID+1, []*Pet{pet})
	if other.Pets[0].HeroRecruit != 0 || !other.Pets[0].nameAllowed(&entity{}) {
		t.Fatal("trade kept authority or locked nickname")
	}
	e.pets.Pets[slot] = nil
	giveTradePets(e.pets, e.char.ID, []*Pet{other.Pets[0]})
	checkRefusal("traded back")
	e.pets.Pets[slot] = pet
	e.aiActor.resident.nextPetQuest = time.Time{}
	w.executeResidentActivity(e, plan, step)
	if !e.eventDone(56) || w.countItem(e, 18554) != 1 || w.hasItem(e, 2478) || w.countItem(e, 18557) != 1 || e.pets.freeCount() != PetSlots {
		t.Fatal("incorrect settlement")
	}
}
