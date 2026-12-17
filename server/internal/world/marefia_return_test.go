package world

import "testing"

func TestResidentMarefiaReturnChecks(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1400, 72, 107)
		prepareSharedAssistResident(w, e)
		e.char.Level, e.char.Charm = 80, 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.Rules.ShareExp = true
		w.Rules.EncounterRate = 1
		e.pets = parsePets("")
		m := w.petFromEnemy(g.Battle.Enemies[1479])
		m.bindMarefiaOwner(e.char.ID)
		m.Level, m.LimitLevel = 17, 20
		m.HP = w.petMaxHP(m)
		m.VariableAI = 10000
		e.pets.Pets[0] = m
		slot := w.addItem(e.inv, w.newItem(g.Items[13061]))
		ticket := e.inv[slot]
		bid := residentBid{Goal: "pet", trainee: m, practiceFeather: ticket}
		reject := func(reason string) {
			t.Helper()
			if w.flyToPractice(e, bid) || e.floor != 1400 || e.inv[slot] != ticket {
				t.Error(reason)
			}
		}
		reject("no quest")
		e.setEventDone(70)
		reject("no necklace")
		w.addItem(e.inv, w.newItem(g.Items[19624]))
		if pet, i := w.katanPracticeReturn(e); pet != m || i != slot {
			t.Error("no valid offer", i)
			return
		}
		for _, id := range []int{2609, 2704, fishingFreight.cargo} {
			i := w.addItem(e.inv, &Item{ID: id})
			reject("hazard or freight")
			e.inv[i] = nil
		}
		ticket.QuestReward = true
		reject("reserved")
		ticket.QuestReward = false
		owner := m.Owner
		m.Owner++
		reject("wrong owner")
		m.Owner = owner
		m.Level = 20
		reject("at cap")
		m.Level = 17
		w.Rules.ShareExp = false
		reject("no training")
		w.Rules.ShareExp = true
		other := *m
		e.pets.Pets[0] = &other
		reject("pet changed")
		e.pets.Pets[0] = m
		if w.flyToPractice(e, residentBid{Goal: "pet"}) {
			t.Error("generic bid")
		}
		for _, id := range []int{13041, 13061} {
			e.inv[slot] = w.newItem(g.Items[id])
			if w.flyToPractice(e, bid) || e.floor != 1400 || e.inv[slot] == nil {
				t.Error("ticket changed", id)
			}
			if _, i := w.katanPracticeReturn(e); id == 13041 && i >= 0 {
				t.Error("group flight")
			}
		}
	})
}
